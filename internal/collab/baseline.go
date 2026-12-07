package collab

import (
	"bytes"
	"time"

	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

// DefaultCoalesceWindow merges consecutive local-FS AI edits into one pending
// update event so multi-step tool edits appear as a single clean review unit.
const DefaultCoalesceWindow = 20 * time.Second

// maxSnapshotBytes mirrors cloud.MaxNoteBytes so recorded events always stay
// within the sync event payload budget.
const maxSnapshotBytes = 16 << 20

// IsSeeded reports whether this store has recorded initial workspace baselines.
func (s *Store) IsSeeded() (bool, error) {
	var seeded bool
	err := s.db.View(func(tx *bolt.Tx) error {
		seeded = tx.Bucket(meta).Get(seededKey) != nil
		return nil
	})
	return seeded, err
}

// SeedBaselines initializes client baselines once for pre-existing notes so
// enabling local-FS tracking does not emit spurious agent creation events.
func (s *Store) SeedBaselines(notes map[string]string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		mb := tx.Bucket(meta)
		if mb.Get(seededKey) != nil {
			return nil
		}
		bb := tx.Bucket(baselines)
		for name, text := range notes {
			if err := store.ValidateNotePath(name); err != nil {
				continue
			}
			if err := bb.Put([]byte(name), []byte(text)); err != nil {
				return err
			}
		}
		return mb.Put(seededKey, []byte("1"))
	})
}

// SetBaseline records a client-authored or cloud-synced note snapshot and
// breaks any open local-FS coalescing window so human edits are never folded
// into an agent update.
func (s *Store) SetBaseline(path, text string) error {
	if err := store.ValidateNotePath(path); err != nil {
		return err
	}
	var timelineChanged bool
	err := s.db.Update(func(tx *bolt.Tx) error {
		bb := tx.Bucket(baselines)
		if cur := bb.Get([]byte(path)); cur == nil || !bytes.Equal(cur, []byte(text)) {
			if err := bb.Put([]byte(path), []byte(text)); err != nil {
				return err
			}
		}
		tb := tx.Bucket(timelines)
		if tb.Get([]byte(path)) != nil {
			t, err := load(tb, path)
			if err != nil {
				return err
			}
			if t.LastLocalID != "" {
				t.LastLocalID = ""
				if err := save(tb, path, t); err != nil {
					return err
				}
				timelineChanged = true
			}
		}
		return nil
	})
	if err == nil && timelineChanged {
		s.revision.Add(1)
	}
	return err
}

// Baseline returns the last client-written or cloud-synced snapshot for path.
func (s *Store) Baseline(path string) (string, bool, error) {
	if err := store.ValidateNotePath(path); err != nil {
		return "", false, err
	}
	var text string
	var ok bool
	err := s.db.View(func(tx *bolt.Tx) error {
		if raw := tx.Bucket(baselines).Get([]byte(path)); raw != nil {
			text, ok = string(raw), true
		}
		return nil
	})
	return text, ok, err
}

// DeleteBaseline removes tracked baselines under path (single note or folder).
func (s *Store) DeleteBaseline(path string) error {
	if !validPrefix(path) {
		return store.ErrPath
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bb := tx.Bucket(baselines)
		for _, key := range matching(bb, path) {
			if err := bb.Delete([]byte(key)); err != nil {
				return err
			}
		}
		return nil
	})
}

// PruneBaselines drops baseline records for notes that no longer exist on disk.
func (s *Store) PruneBaselines(present map[string]bool) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		bb := tx.Bucket(baselines)
		var stale [][]byte
		if err := bb.ForEach(func(k, _ []byte) error {
			if !present[string(k)] {
				stale = append(stale, append([]byte(nil), k...))
			}
			return nil
		}); err != nil {
			return err
		}
		for _, k := range stale {
			if err := bb.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}

// RecordExternalUpdate compares diskText against the last client/synced baseline.
// Under the assumption that human edits always happen inside Mu, any unaccounted
// on-disk modification is recorded as an AuthorAgent KindUpdate event (coalescing
// consecutive still-pending local-FS edits within coalesceWindow).
func (s *Store) RecordExternalUpdate(path, diskText string, coalesceWindow time.Duration, frozenEventID string) (Event, bool, error) {
	return s.recordExternalUpdateAt(path, diskText, time.Now().UTC(), coalesceWindow, frozenEventID)
}

func (s *Store) recordExternalUpdateAt(path, diskText string, now time.Time, coalesceWindow time.Duration, frozenEventID string) (Event, bool, error) {
	if err := store.ValidateNotePath(path); err != nil {
		return Event{}, false, err
	}
	var (
		recorded Event
		changed  bool
	)
	err := s.db.Update(func(tx *bolt.Tx) error {
		bb := tx.Bucket(baselines)
		key := []byte(path)
		raw := bb.Get(key)
		seeded := tx.Bucket(meta).Get(seededKey) != nil
		var before string
		if raw == nil {
			if !seeded {
				return bb.Put(key, []byte(diskText))
			}
			before = ""
		} else {
			before = string(raw)
			if before == diskText {
				return nil
			}
		}

		tb := tx.Bucket(timelines)
		t, err := load(tb, path)
		if err != nil {
			return err
		}

		summary := SummarizeDiff(before, diskText)
		snapBefore, snapAfter := before, diskText
		if len(snapBefore) > maxSnapshotBytes || len(snapAfter) > maxSnapshotBytes {
			snapBefore, snapAfter = "", ""
		}

		if coalesceWindow > 0 && t.LastLocalID != "" && len(t.Events) > 0 {
			last := &t.Events[len(t.Events)-1]
			if last.ID == t.LastLocalID &&
				t.Pending[last.ID] &&
				last.Kind == KindUpdate &&
				last.Author == AuthorAgent &&
				!last.Reverted &&
				last.ID != frozenEventID &&
				!now.Before(last.CreatedAt) &&
				now.Sub(last.CreatedAt) <= coalesceWindow &&
				last.Before != diskText {
				if len(last.Before) <= maxSnapshotBytes && len(diskText) <= maxSnapshotBytes {
					last.After = diskText
					last.Summary = SummarizeDiff(last.Before, diskText)
				} else {
					last.Before, last.After = "", ""
					last.Summary = summary
				}
				last.CreatedAt = now
				for i := range t.Events {
					ev := &t.Events[i]
					if ev.Kind == KindComment && ev.Author == AuthorUser && !ev.CreatedAt.After(now) {
						ev.Addressed = true
					}
				}
				if err := save(tb, path, t); err != nil {
					return err
				}
				if err := bb.Put(key, []byte(diskText)); err != nil {
					return err
				}
				recorded, changed = *last, true
				return nil
			}
		}

		ev := New(Event{
			Kind:      KindUpdate,
			Author:    AuthorAgent,
			Summary:   summary,
			Before:    snapBefore,
			After:     snapAfter,
			CreatedAt: now,
		})
		merged, added, _, err := MergeEvents(t.Events, []Event{ev})
		if err != nil {
			return err
		}
		if len(added) > 0 {
			t.Pending[ev.ID] = true
		}
		for _, item := range merged {
			if item.ID == ev.ID {
				ev = item
				break
			}
		}
		t.Events = merged
		t.LastLocalID = ev.ID
		if err := save(tb, path, t); err != nil {
			return err
		}
		if err := bb.Put(key, []byte(diskText)); err != nil {
			return err
		}
		recorded, changed = ev, true
		return nil
	})
	if err == nil && changed {
		s.revision.Add(1)
	}
	return recorded, changed, err
}
