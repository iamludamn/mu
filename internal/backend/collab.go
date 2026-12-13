package backend

import (
	"encoding/json"
	"io/fs"
	"net/http"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

var (
	events         = []byte("events")
	eventRevisions = []byte("event-revisions")
)

type eventList struct {
	Events []collab.Event `json:"events"`
}

func readEvents(tx *bolt.Tx, key []byte) ([]collab.Event, error) {
	items := []collab.Event{}
	var err error
	if raw := tx.Bucket(events).Get(key); raw != nil {
		err = json.Unmarshal(raw, &items)
	}
	return items, err
}

func saveEvents(tx *bolt.Tx, key []byte, items []collab.Event) error {
	collab.TrimSnapshots(items, nil)
	raw, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if err := tx.Bucket(events).Put(key, raw); err != nil {
		return err
	}
	return tx.Bucket(eventRevisions).Put(key, []byte(cloud.Revision(string(raw))))
}

func appendEvents(tx *bolt.Tx, key []byte, incoming []collab.Event) (eventList, error) {
	for _, ev := range incoming {
		if len(ev.Before) > cloud.MaxNoteBytes || len(ev.After) > cloud.MaxNoteBytes || len(ev.Body)+len(ev.Quote) > cloud.MaxNoteBytes {
			return eventList{}, errSize
		}
	}
	items, err := readEvents(tx, key)
	if err != nil {
		return eventList{}, err
	}
	// The server serializes edits against reads and replies. Return the
	// authoritative comment unchanged on conflict so the client can recover.
	current := make(map[string]*collab.Event, len(items))
	for i := range items {
		current[items[i].ID] = &items[i]
	}
	accepted := make([]collab.Event, 0, len(incoming))
	for _, ev := range incoming {
		if old, ok := current[ev.ID]; ok && ev.Version > old.Version && (old.Version != ev.BaseVersion || !old.OpenComment()) {
			continue
		}
		ev.BaseVersion = 0
		accepted = append(accepted, ev)
	}
	merged, _, changed, err := collab.MergeEvents(items, accepted)
	if err == nil && changed {
		err = saveEvents(tx, key, merged)
	}
	return eventList{merged}, err
}

func (n *Notebook) addEvents(name string, incoming []collab.Event) (eventList, error) {
	if err := store.ValidateNotePath(name); err != nil {
		return eventList{}, err
	}
	var result eventList
	err := n.db.Update(func(tx *bolt.Tx) error {
		key := []byte(name)
		if tx.Bucket(revisions).Get(key) == nil {
			return fs.ErrNotExist
		}
		var err error
		result, err = appendEvents(tx, key, incoming)
		return err
	})
	return result, err
}

func writeJSON(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (n *Notebook) eventsHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Mu-Workspace") != n.id {
		apiError(w, errStale)
		return
	}
	name := r.URL.Query().Get("path")
	if err := store.ValidateNotePath(name); err != nil {
		apiError(w, err)
		return
	}
	var result eventList
	var err error
	switch r.Method {
	case http.MethodGet:
		err = n.db.View(func(tx *bolt.Tx) error {
			result.Events, err = readEvents(tx, []byte(name))
			return err
		})
	case http.MethodPost:
		var input struct {
			collab.Event
			Events []collab.Event `json:"events"`
		}
		// A batch can contain both snapshots of a maximum-size Markdown note.
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, cloud.MaxEventRequestBytes)).Decode(&input); err != nil {
			apiError(w, collab.ErrEvent)
			return
		}
		if input.Events == nil {
			input.Events = []collab.Event{input.Event}
		}
		result, err = n.addEvents(name, input.Events)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, result)
}

type timelineResult struct {
	Note
	eventList
}

func (n *Notebook) timeline(name, since string) (timelineResult, error) {
	var result timelineResult
	if err := store.ValidateNotePath(name); err != nil {
		return result, err
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		key := []byte(name)
		rev := tx.Bucket(revisions).Get(key)
		if rev == nil {
			return fs.ErrNotExist
		}
		result.Note = Note{Content: string(tx.Bucket(notes).Get(key)), Revision: string(rev)}
		items, err := readEvents(tx, key)
		if err != nil {
			return err
		}
		all := items
		for i, ev := range items {
			if ev.ID == since {
				items = items[i+1:]
				break
			}
		}
		changed := false
		for i := range items {
			if items[i].Kind == collab.KindComment && items[i].Author == collab.AuthorUser && !items[i].Read {
				items[i].Read, changed = true, true
			}
		}
		if changed {
			if err := saveEvents(tx, key, all); err != nil {
				return err
			}
		}
		result.Events = items
		return nil
	})
	return result, err
}
