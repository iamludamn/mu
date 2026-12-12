//go:build !js

package webworkspace

import (
	"errors"
	"io/fs"
	"log"
	"maps"
	"time"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webmodel"
)

const editLeaseTime = time.Minute

type editLease struct {
	webmodel.EditContext
	seen time.Time
}

func (w *Workspace) EditContext(e webmodel.EditContext) {
	if e.Client == "" || (e.Path != "" && store.ValidateNotePath(e.Path) != nil) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	old, ok := w.leases[e.Client]
	if ok && e.Seq <= old.Seq {
		return
	}
	w.leases[e.Client] = editLease{e, time.Now()}
	if e.Dirty && w.cancelSync != nil {
		// A PUT may already have committed. Let it finish and checkpoint
		// the uploaded revision before syncing the next edit. Pulls check
		// the active draft again after network I/O.
		w.deferred = true
	}
	if w.deferred && !w.dirtyLocked("") {
		w.deferred = false
		w.RequestSync()
	}
}

func (w *Workspace) dirtyLocked(path string) bool {
	now := time.Now()
	for client, l := range w.leases {
		age := now.Sub(l.seen)
		if age > 2*editLeaseTime {
			delete(w.leases, client)
		}
		if age <= editLeaseTime && l.Dirty && l.Path != "" && (path == "" || path == l.Path) {
			return true
		}
	}
	return false
}

func (w *Workspace) dirty(path string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dirtyLocked(path)
}

// Only the last update can be folded into a later one. If two viewers
// review different events in a note, protect the most recent frozen update.
func (w *Workspace) frozenFor(path string) string {
	w.mu.Lock()
	var ids []string
	for _, l := range w.leases {
		if l.Path == path && l.Frozen != "" && time.Since(l.seen) <= editLeaseTime {
			ids = append(ids, l.Frozen)
		}
	}
	w.mu.Unlock()
	if len(ids) == 0 {
		return ""
	}
	if len(ids) == 1 {
		return ids[0]
	}
	events, _ := w.Timelines.Events(path)
	for i := len(events) - 1; i >= 0; i-- {
		for _, id := range ids {
			if events[i].ID == id {
				return id
			}
		}
	}
	return ""
}

func (w *Workspace) watchFiles() {
	defer w.workers.Done()
	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()
	var timer *time.Timer
	var due <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-ticker.C:
			changed, err := w.refreshFiles()
			if err != nil {
				log.Printf("Could not check workspace changes: %v", err)
			}
			if changed {
				if timer == nil {
					timer = time.NewTimer(5 * time.Second)
				} else {
					timer.Reset(5 * time.Second)
				}
				due = timer.C
			}
		case <-due:
			due = nil
			w.RequestSync()
		}
	}
}

func (w *Workspace) refreshFiles() (bool, error) {
	w.watchMu.Lock()
	defer w.watchMu.Unlock()
	var changed bool
	err := w.Files.WithNoteSnapshot(func(next map[string]store.NoteStamp, read func(string) (string, error)) error {
		if w.inspected == nil {
			seeded, err := w.Timelines.IsSeeded()
			if err != nil {
				return err
			}
			if !seeded {
				notes := make(map[string]string, len(next))
				for path := range next {
					text, err := read(path)
					if err == nil {
						notes[path] = text
					}
				}
				if err := w.Timelines.SeedBaselines(notes); err != nil {
					return err
				}
				w.inspected = maps.Clone(next)
			} else {
				w.inspected = make(map[string]store.NoteStamp)
			}
		}
		if !maps.Equal(w.observed, next) {
			w.FilesChanged()
		}
		// Keep inspected independent so edits that happen while a tab has a
		// dirty buffer are checked once it has saved or released its lease.
		for path, stamp := range next {
			if old, ok := w.inspected[path]; ok && old == stamp {
				continue
			}
			if w.dirty(path) {
				continue
			}
			body, err := read(path)
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, store.ErrNote) {
				continue
			}
			if err != nil {
				return err
			}
			_, recorded, err := w.Timelines.RecordExternalUpdate(path, body, collab.DefaultCoalesceWindow, w.frozenFor(path))
			if err != nil {
				return err
			}
			changed = changed || recorded
			w.inspected[path] = stamp
		}
		if w.observed == nil || !maps.Equal(w.observed, next) {
			present := make(map[string]bool, len(next))
			for path := range next {
				present[path] = true
			}
			if err := w.Timelines.PruneBaselines(present); err != nil {
				return err
			}
			for path := range w.inspected {
				if !present[path] {
					delete(w.inspected, path)
				}
			}
		}
		w.observed = next
		return nil
	})
	return changed, err
}
