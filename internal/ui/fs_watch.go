//go:build !js

package ui

import (
	"context"
	"maps"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/iamludamn/mu/internal/collab"
)

const (
	localWatchInterval = 1500 * time.Millisecond
	externalSyncDelay  = 5 * time.Second
)

func (a *App) initBaselines() {
	tl := a.cloud.timelines
	if tl == nil {
		return
	}
	seeded, err := tl.IsSeeded()
	if err != nil {
		a.report(err)
		return
	}
	if !seeded {
		notes := make(map[string]string, len(a.catalog))
		for name, entry := range a.catalog {
			if entry.Dir {
				continue
			}
			body, err := a.files.Read(name)
			if err == nil {
				notes[name] = body
			}
		}
		if err := tl.SeedBaselines(notes); err != nil {
			a.report(err)
		}
		return
	}
	if a.detectExternalChanges() {
		a.scheduleExternalSync()
	}
}

// detectExternalChange checks one note against its tracked client baseline.
func (a *App) detectExternalChange(name, body string) bool {
	tl := a.cloud.timelines
	if tl == nil || name == "" {
		return false
	}
	if a.draft != nil && a.draft.DirtyFor(name) {
		return false
	}
	_, recorded, err := tl.RecordExternalUpdate(name, body, collab.DefaultCoalesceWindow, a.diffEventID)
	if err != nil {
		a.report(err)
		return false
	}
	return recorded
}

// detectExternalChanges scans all non-dirty workspace notes against their
// client baselines, turning unaccounted local-FS writes into AuthorAgent events.
func (a *App) detectExternalChanges() bool {
	tl := a.cloud.timelines
	if tl == nil {
		return false
	}
	present := make(map[string]bool, len(a.catalog))
	anyRecorded := false
	for name, entry := range a.catalog {
		if entry.Dir {
			continue
		}
		present[name] = true
		if a.draft != nil && a.draft.DirtyFor(name) {
			continue
		}
		body, err := a.files.Read(name)
		if err != nil {
			continue
		}
		_, recorded, err := tl.RecordExternalUpdate(name, body, collab.DefaultCoalesceWindow, a.diffEventID)
		if err != nil {
			a.report(err)
			continue
		}
		if recorded {
			anyRecorded = true
		}
	}
	if err := tl.PruneBaselines(present); err != nil {
		a.report(err)
	}
	return anyRecorded
}

func (a *App) scheduleExternalSync() {
	s := &a.cloud
	if s.request == nil {
		return
	}
	s.debounceMu.Lock()
	defer s.debounceMu.Unlock()
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
	}
	request := s.request
	s.debounceTimer = time.AfterFunc(externalSyncDelay, func() {
		select {
		case request <- struct{}{}:
		default:
		}
	})
}

func (a *App) stopExternalSyncTimer() {
	s := &a.cloud
	s.debounceMu.Lock()
	defer s.debounceMu.Unlock()
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
		s.debounceTimer = nil
	}
}

// StartLocalWatch polls note metadata on desktop so local-FS AI edits surface
// live in Mu even when the window is unfocused or split-screen.
func (a *App) StartLocalWatch() {
	if runtime.GOOS == "ios" || a.cloud.timelines == nil {
		return
	}
	s := &a.cloud
	if s.watchCancel != nil {
		s.watchCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.watchCancel = cancel
	s.workers.Add(1)
	go func() {
		defer s.workers.Done()
		prev, _ := a.files.NoteStamps()
		ticker := time.NewTicker(localWatchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cur, err := a.files.NoteStamps()
				if err != nil || maps.Equal(prev, cur) {
					continue
				}
				prev = cur
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					a.Refresh()
					if a.wake != nil {
						a.wake()
					}
				})
			}
		}
	}()
}
