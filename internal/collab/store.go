//go:build !js

package collab

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync/atomic"
	"time"

	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

var timelines = []byte("timelines")
var renames = []byte("renames")
var renameQueue = []byte("queue")
var baselines = []byte("baselines")
var meta = []byte("meta")
var seededKey = []byte("baselines-seeded")

type PathRename struct {
	ID   string
	From string
	To   string
}

type Store struct {
	db       *bolt.DB
	revision atomic.Uint64
}

// Revision changes after a timeline transaction commits.
func (s *Store) Revision() uint64 { return s.revision.Load() }

func (s *Store) update(fn func(*bolt.Tx) error) error {
	if err := s.db.Update(fn); err != nil {
		return err
	}
	s.revision.Add(1)
	return nil
}

type timeline struct {
	Events      []Event
	Pending     map[string]bool
	Remote      map[string]string
	LastLocalID string `json:",omitempty"`
}

func Open(file string) (*Store, error) {
	db, err := bolt.Open(file, 0600, &bolt.Options{Timeout: time.Second})
	if errors.Is(err, bolt.ErrTimeout) {
		return nil, fmt.Errorf("this workspace is already open in another Mu process: %w", err)
	}
	if err != nil {
		return nil, err
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		for _, bucket := range [][]byte{timelines, renames, baselines, meta} {
			if _, err := tx.CreateBucketIfNotExists(bucket); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func load(b *bolt.Bucket, path string) (timeline, error) {
	t := timeline{Events: []Event{}, Pending: map[string]bool{}, Remote: map[string]string{}}
	if raw := b.Get([]byte(path)); raw != nil {
		err := json.Unmarshal(raw, &t)
		if t.Pending == nil {
			t.Pending = map[string]bool{}
		}
		if t.Remote == nil {
			t.Remote = map[string]string{}
		}
		return t, err
	}
	return t, nil
}

func save(b *bolt.Bucket, path string, t timeline) error {
	TrimSnapshots(t.Events, t.Pending)
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return b.Put([]byte(path), raw)
}

func (s *Store) read(path string) (timeline, error) {
	if err := store.ValidateNotePath(path); err != nil {
		return timeline{}, err
	}
	var t timeline
	err := s.db.View(func(tx *bolt.Tx) error {
		var err error
		t, err = load(tx.Bucket(timelines), path)
		return err
	})
	return t, err
}

func (s *Store) Events(path string) ([]Event, error) {
	t, err := s.read(path)
	return t.Events, err
}

func (s *Store) PendingPush(path string) ([]Event, error) {
	pending, _, err := s.SyncState(path, "")
	return pending, err
}

func (s *Store) SyncState(path, workspace string) (pending []Event, remoteRevision string, err error) {
	t, err := s.read(path)
	for _, ev := range t.Events {
		if t.Pending[ev.ID] {
			ev.Reverted = false
			pending = append(pending, ev)
		}
	}
	return pending, t.Remote[workspace], err
}

func (s *Store) edit(path string, fn func(*timeline) (bool, error)) error {
	if err := store.ValidateNotePath(path); err != nil {
		return err
	}
	return s.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(timelines)
		t, err := load(b, path)
		if err != nil {
			return err
		}
		changed, err := fn(&t)
		if err != nil || !changed {
			return err
		}
		return save(b, path, t)
	})
}

var ErrCommentChanged = errors.New("comment changed or was read, reopen the selection to continue")

// PrepareComment checks the version the composer opened. The caller must
// read the events and commit the result in the same write transaction.
func PrepareComment(events []Event, input Event) (Event, bool, error) {
	input.Body = strings.TrimSpace(input.Body)
	// A timeline edit can retain a missing or obsolete anchor. Only a new
	// selection comment requires a quote and a position.
	if input.Body == "" || input.QuoteStart < 0 || input.ID == "" && (input.QuoteStart == 0 || strings.TrimSpace(input.Quote) == "") {
		return Event{}, false, ErrEvent
	}
	for _, old := range events {
		if !old.OpenComment() || old.Quote != input.Quote {
			continue
		}
		if input.ID == "" && old.QuoteStart == input.QuoteStart {
			return Event{}, false, ErrCommentChanged
		}
		if old.ID != input.ID {
			continue
		}
		if old.Version != input.Version {
			return Event{}, false, ErrCommentChanged
		}
		if old.Body == input.Body {
			return old, false, nil
		}
		old.BaseVersion = old.Version
		old.Version++
		old.Body = input.Body
		if input.QuoteStart > 0 {
			old.QuoteStart = input.QuoteStart
		}
		return old, true, nil
	}
	if input.ID != "" {
		return Event{}, false, ErrCommentChanged
	}
	return New(Event{Kind: KindComment, Author: AuthorUser, Quote: input.Quote, QuoteStart: input.QuoteStart, Body: input.Body}), true, nil
}

func (s *Store) SaveComment(path string, input Event) (Event, error) {
	var result Event
	err := s.edit(path, func(t *timeline) (bool, error) {
		ev, changed, err := PrepareComment(t.Events, input)
		result = ev
		if err != nil || !changed {
			return false, err
		}
		if input.ID == "" {
			t.Events, _, _, err = MergeEvents(t.Events, []Event{ev})
		} else {
			for i, old := range t.Events {
				if old.ID == ev.ID {
					if t.Pending[ev.ID] {
						result.BaseVersion = old.BaseVersion
					}
					t.Events[i] = result
					break
				}
			}
		}
		t.Pending[ev.ID] = true
		return true, err
	})
	return result, err
}

func (s *Store) Append(path string, ev Event) (Event, error) {
	ev = New(ev)
	err := s.edit(path, func(t *timeline) (bool, error) {
		merged, added, changed, err := MergeEvents(t.Events, []Event{ev})
		if err != nil {
			return false, err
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
		return changed, nil
	})
	return ev, err
}

func (s *Store) Merge(path string, remote []Event) (bool, error) {
	var changed bool
	err := s.edit(path, func(t *timeline) (bool, error) {
		var err error
		t.Events, _, changed, err = MergeEvents(t.Events, remote)
		return changed, err
	})
	return changed && err == nil, err
}

// MergeSynced checkpoints the observed revision and acknowledges only submitted
// events that appear in the server response.
func (s *Store) MergeSynced(path, workspace, revision string, remote, submitted []Event) (bool, error) {
	var changed bool
	err := s.edit(path, func(t *timeline) (bool, error) {
		// An acknowledgement can race another local save. Only acknowledge
		// the submitted version. If a read or another editor won on the server,
		// keep both the authoritative text and the unsent addition.
		sent := make(map[string]Event, len(submitted))
		for _, ev := range submitted {
			sent[ev.ID] = ev
		}
		server := make(map[string]*Event, len(remote))
		for i := range remote {
			server[remote[i].ID] = &remote[i]
		}
		var recovered []Event
		for i := range t.Events {
			local := &t.Events[i]
			posted, ok := sent[local.ID]
			saved, found := server[local.ID]
			if !found || !t.Pending[local.ID] || local.Kind != KindComment || local.Author != AuthorUser {
				continue
			}
			// A pull can also start before the local save. Treat the fetched
			// base as unchanged, but preserve a draft if the server moved ahead.
			if !ok && saved.OpenComment() && saved.Version == local.BaseVersion {
				continue
			}
			if ok && saved.Version == posted.Version && saved.Body == posted.Body {
				if local.Version == posted.Version {
					local.BaseVersion = 0
					continue
				}
				if saved.OpenComment() {
					local.BaseVersion = saved.Version
					delete(sent, local.ID)
					continue
				}
			}
			if local.Body != saved.Body {
				draft := New(Event{Kind: KindComment, Author: AuthorUser, Quote: local.Quote, QuoteStart: local.QuoteStart, Body: local.Body})
				recovered = append(recovered, draft)
				t.Pending[draft.ID] = true
			}
			*local = *saved
			delete(t.Pending, local.ID)
			changed = true
		}
		merged, _, updated, err := MergeEvents(t.Events, append(recovered, remote...))
		t.Events = merged
		changed = changed || updated
		if err != nil {
			return false, err
		}
		write := changed || len(submitted) > 0 || t.Remote[workspace] != revision
		t.Remote[workspace] = revision
		for _, ev := range sent {
			if _, ok := server[ev.ID]; ok && t.Pending[ev.ID] {
				delete(t.Pending, ev.ID)
				if t.LastLocalID == ev.ID {
					t.LastLocalID = ""
				}
				write = true
			}
		}
		if t.LastLocalID != "" && !t.Pending[t.LastLocalID] {
			t.LastLocalID = ""
			write = true
		}
		return write, nil
	})
	return changed && err == nil, err
}

func (s *Store) MarkPushed(path string, ids []string) error {
	return s.edit(path, func(t *timeline) (bool, error) {
		var changed bool
		for _, id := range ids {
			if t.Pending[id] {
				delete(t.Pending, id)
				changed = true
			}
		}
		return changed, nil
	})
}

// SetReverted updates the local review status without queuing a timeline event.
func (s *Store) SetReverted(path, id string, reverted bool) error {
	return s.edit(path, func(t *timeline) (bool, error) {
		for i := range t.Events {
			ev := &t.Events[i]
			if ev.ID == id && ev.Kind == KindUpdate && ev.Author == AuthorAgent {
				changed := ev.Reverted != reverted
				ev.Reverted = reverted
				return changed, nil
			}
		}
		return false, ErrEvent
	})
}

func (s *Store) Rename(oldPath, newPath string) error {
	return s.rename(oldPath, newPath, false)
}

// QueueRename moves local history and records the move for the next cloud sync.
func (s *Store) QueueRename(oldPath, newPath string) error {
	return s.rename(oldPath, newPath, true)
}

func (s *Store) rename(oldPath, newPath string, queue bool) error {
	if !validPrefix(oldPath) || !validPrefix(newPath) {
		return store.ErrPath
	}
	if oldPath == newPath {
		return nil
	}
	if strings.HasPrefix(newPath, oldPath+"/") {
		return store.ErrPath
	}
	return s.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(timelines)
		for _, from := range matching(b, oldPath) {
			to := newPath + strings.TrimPrefix(from, oldPath)
			t, err := load(b, from)
			if err != nil {
				return err
			}
			dst, err := load(b, to)
			if err != nil {
				return err
			}
			dst.Events, _, _, err = MergeEvents(dst.Events, t.Events)
			if err != nil {
				return err
			}
			for id := range t.Pending {
				dst.Pending[id] = true
			}
			if err := save(b, to, dst); err != nil {
				return err
			}
			if err := b.Delete([]byte(from)); err != nil {
				return err
			}
		}
		if bb := tx.Bucket(baselines); bb != nil {
			for _, from := range matching(bb, oldPath) {
				to := newPath + strings.TrimPrefix(from, oldPath)
				raw := append([]byte(nil), bb.Get([]byte(from))...)
				if err := bb.Put([]byte(to), raw); err != nil {
					return err
				}
				if err := bb.Delete([]byte(from)); err != nil {
					return err
				}
			}
		}
		if queue {
			b := tx.Bucket(renames)
			moves, err := readRenames(b)
			if err != nil {
				return err
			}
			moves = append(moves, PathRename{ID: rand.Text(), From: oldPath, To: newPath})
			return saveRenames(b, moves)
		}
		return nil
	})
}

func readRenames(b *bolt.Bucket) ([]PathRename, error) {
	var moves []PathRename
	var err error
	if raw := b.Get(renameQueue); raw != nil {
		err = json.Unmarshal(raw, &moves)
	}
	return moves, err
}

func saveRenames(b *bolt.Bucket, moves []PathRename) error {
	if len(moves) == 0 {
		return b.Delete(renameQueue)
	}
	raw, err := json.Marshal(moves)
	if err != nil {
		return err
	}
	return b.Put(renameQueue, raw)
}

func (s *Store) PendingRenames() ([]PathRename, error) {
	var moves []PathRename
	err := s.db.View(func(tx *bolt.Tx) error {
		var err error
		moves, err = readRenames(tx.Bucket(renames))
		return err
	})
	return moves, err
}

func (s *Store) MarkRenamesPushed(moves []PathRename) error {
	if len(moves) == 0 {
		return nil
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(renames)
		queue, err := readRenames(b)
		if err != nil {
			return err
		}
		if len(queue) < len(moves) || queue[len(moves)-1].ID != moves[len(moves)-1].ID {
			return store.ErrConflict
		}
		return saveRenames(b, queue[len(moves):])
	})
}

func (s *Store) Delete(path string) error {
	if !validPrefix(path) {
		return store.ErrPath
	}
	return s.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(timelines)
		for _, key := range matching(b, path) {
			if err := b.Delete([]byte(key)); err != nil {
				return err
			}
		}
		if bb := tx.Bucket(baselines); bb != nil {
			for _, key := range matching(bb, path) {
				if err := bb.Delete([]byte(key)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func validPrefix(path string) bool {
	return fs.ValidPath(path) && path != "." && !strings.ContainsAny(path, "\\:\x00")
}

func matching(b *bolt.Bucket, path string) []string {
	var keys []string
	if b.Get([]byte(path)) != nil {
		keys = append(keys, path)
	}
	prefix := path + "/"
	cursor := b.Cursor()
	for k, _ := cursor.Seek([]byte(prefix)); strings.HasPrefix(string(k), prefix); k, _ = cursor.Next() {
		keys = append(keys, string(k))
	}
	return keys
}
