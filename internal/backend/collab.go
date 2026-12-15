package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"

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

// Serialize selection validation, addressing and the one reply with note writes,
// timeline reads and sync. The exact selection and plain body identify retries.
func (n *Notebook) settleComments(in settleInput) (collab.Event, error) {
	if err := store.ValidateNotePath(in.Path); err != nil {
		return collab.Event{}, err
	}
	refs := slices.Clone(in.Comments)
	slices.SortFunc(refs, func(a, b collab.CommentRef) int { return strings.Compare(a.ID, b.ID) })
	reply := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorAgent, Body: strings.TrimSpace(in.Body), Settles: refs}).PlainReply()
	if len(refs) == 0 || strings.TrimSpace(reply.Body) == "" || in.Revision == "" {
		return collab.Event{}, errors.New("provide comments, a nonempty summary and the current note revision")
	}
	if len(reply.Body) > cloud.MaxNoteBytes {
		return collab.Event{}, errSize
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		key := []byte(in.Path)
		revision := tx.Bucket(revisions).Get(key)
		if revision == nil {
			return fs.ErrNotExist
		}
		items, err := readEvents(tx, key)
		if err != nil {
			return err
		}
		users := make(map[string]*collab.Event)
		for i := range items {
			ev := &items[i]
			if ev.Kind != collab.KindComment {
				continue
			}
			if ev.Author == collab.AuthorUser {
				users[ev.ID] = ev
			} else if slices.Equal(ev.Settles, refs) && ev.Body == reply.Body {
				// A later note edit must not turn a successful retry into a second post.
				reply = *ev
				return nil
			}
		}
		if string(revision) != in.Revision {
			return errors.New("note changed, reread get_timeline before settling")
		}
		for i, ref := range refs {
			if i > 0 && refs[i-1].ID == ref.ID {
				return fmt.Errorf("duplicate comment %q", ref.ID)
			}
			ev := users[ref.ID]
			if ev == nil || !ev.Read || ev.Addressed || ev.Version != ref.Version {
				return fmt.Errorf("comment %q is missing, unread, already addressed or changed; reread get_timeline", ref.ID)
			}
		}
		merged, _, _, err := collab.MergeEvents(items, []collab.Event{reply})
		if err != nil {
			return err
		}
		return saveEvents(tx, key, merged)
	})
	return reply, err
}

func writeJSON(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

// Browser review is read-only. Never expose the comment stream or mark it read.
func (n *Notebook) updatesHTTP(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("path")
	if err := store.ValidateNotePath(name); err != nil {
		apiError(w, err)
		return
	}
	result := eventList{Events: []collab.Event{}}
	err := n.db.View(func(tx *bolt.Tx) error {
		key := []byte(name)
		rev := tx.Bucket(revisions).Get(key)
		if r.Header.Get("Mu-Workspace") != n.id || rev == nil || r.Header.Get("If-Match") != strconv.Quote(string(rev)) {
			return errStale
		}
		items, err := readEvents(tx, key)
		if err != nil {
			return err
		}
		for _, ev := range items {
			if ev.Kind == collab.KindUpdate && ev.Author == collab.AuthorAgent {
				result.Events = append(result.Events, ev)
			}
		}
		return nil
	})
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, result)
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

func uniqueCommentRefs(in []collab.CommentRef) ([]collab.CommentRef, error) {
	if len(in) == 0 {
		return nil, nil
	}
	refs := slices.Clone(in)
	slices.SortFunc(refs, func(a, b collab.CommentRef) int { return strings.Compare(a.ID, b.ID) })
	for i, ref := range refs {
		if strings.TrimSpace(ref.ID) == "" {
			return nil, errors.New("comment id is required")
		}
		if i > 0 && refs[i-1].ID == ref.ID {
			return nil, fmt.Errorf("duplicate comment %q", ref.ID)
		}
	}
	return refs, nil
}

func validatePendingComments(items []collab.Event, refs []collab.CommentRef) error {
	users := make(map[string]collab.Event)
	for _, ev := range items {
		if ev.Kind == collab.KindComment && ev.Author == collab.AuthorUser {
			users[ev.ID] = ev
		}
	}
	for _, ref := range refs {
		ev, ok := users[ref.ID]
		if !ok || ev.Addressed || ev.Version != ref.Version {
			return fmt.Errorf("comment %q is missing, already addressed or changed", ref.ID)
		}
	}
	return nil
}

func (n *Notebook) timeline(name, since string, commentRefs []collab.CommentRef) (timelineResult, error) {
	var result timelineResult
	if err := store.ValidateNotePath(name); err != nil {
		return result, err
	}
	// Omission requests the timeline. An explicit empty selection must
	// never turn into a request to mark every comment read.
	if commentRefs != nil && len(commentRefs) == 0 {
		return result, errors.New("comments must contain at least one reference")
	}
	if since != "" && len(commentRefs) > 0 {
		return result, errors.New("cannot combine since_id and comments")
	}
	refs, err := uniqueCommentRefs(commentRefs)
	if err != nil {
		return result, err
	}
	err = n.db.Update(func(tx *bolt.Tx) error {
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
		if len(refs) > 0 {
			if err := validatePendingComments(items, refs); err != nil {
				return err
			}
			wanted := make(map[string]struct{}, len(refs))
			for _, ref := range refs {
				wanted[ref.ID] = struct{}{}
			}
			selected := make([]collab.Event, 0, len(refs))
			changed := false
			for i := range items {
				if items[i].Kind != collab.KindComment || items[i].Author != collab.AuthorUser {
					continue
				}
				if _, ok := wanted[items[i].ID]; !ok {
					continue
				}
				if !items[i].Read {
					items[i].Read, changed = true, true
				}
				selected = append(selected, items[i])
			}
			if changed {
				if err := saveEvents(tx, key, items); err != nil {
					return err
				}
			}
			result.Events = selected
			return nil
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
