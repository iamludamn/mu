package backend

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

var (
	events         = []byte("events")
	eventRevisions = []byte("event-revisions")
	webhooks       = []byte("webhooks")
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

func appendEvents(tx *bolt.Tx, key []byte, incoming []collab.Event) (eventList, []collab.Event, error) {
	for _, ev := range incoming {
		if len(ev.Before) > cloud.MaxNoteBytes || len(ev.After) > cloud.MaxNoteBytes || len(ev.Body)+len(ev.Quote) > cloud.MaxNoteBytes {
			return eventList{}, nil, errSize
		}
	}
	items, err := readEvents(tx, key)
	if err != nil {
		return eventList{}, nil, err
	}
	merged, added, changed, err := collab.MergeEvents(items, incoming)
	if err == nil && changed {
		err = saveEvents(tx, key, merged)
	}
	return eventList{merged}, added, err
}

func (n *Notebook) addEvents(name string, incoming []collab.Event) (eventList, error) {
	if err := store.ValidateNotePath(name); err != nil {
		return eventList{}, err
	}
	n.mutations.Lock()
	defer n.mutations.Unlock()
	var result eventList
	var added []collab.Event
	err := n.db.Update(func(tx *bolt.Tx) error {
		key := []byte(name)
		if tx.Bucket(revisions).Get(key) == nil {
			return fs.ErrNotExist
		}
		var err error
		result, added, err = appendEvents(tx, key, incoming)
		return err
	})
	if err == nil {
		n.notifier.enqueue(name, added)
	}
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

func (n *Notebook) webhookHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Mu-Workspace") != n.id {
		apiError(w, errStale)
		return
	}
	name := r.URL.Query().Get("path")
	if name != "" && store.ValidateNotePath(name) != nil {
		apiError(w, store.ErrPath)
		return
	}
	var err error
	switch r.Method {
	case http.MethodGet:
		var binding collab.WebhookBinding
		binding, err = n.webhookBinding(name, false)
		if err == nil {
			writeJSON(w, binding)
			return
		}
	case http.MethodPut, http.MethodDelete:
		var binding collab.WebhookBinding
		if r.Method == http.MethodPut {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&binding); err != nil || strings.TrimSpace(binding.URL) == "" {
				apiError(w, errWebhookURL)
				return
			}
		}
		err = n.setWebhook(name, binding)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	apiError(w, err)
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
	err := n.db.View(func(tx *bolt.Tx) error {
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
		for i, ev := range items {
			if ev.ID == since {
				items = items[i+1:]
				break
			}
		}
		result.Events = items
		return nil
	})
	return result, err
}
