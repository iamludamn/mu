// Package backend serves one persistent notebook to sync and MCP clients.
package backend

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io/fs"
	"path"
	"time"
	"unicode/utf8"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

var (
	notes     = []byte("notes")
	revisions = []byte("revisions")
	meta      = []byte("meta")
	errStale  = errors.New("note has changed; read its latest revision and retry")
	errShape  = errors.New("path conflicts with a note or folder")
	errSize   = errors.New("note exceeds 16 MiB")
)

type Notebook struct {
	readers revealHub
	db      *bolt.DB
	id      string
}

func Open(file string) (*Notebook, error) {
	db, err := bolt.Open(file, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return nil, err
	}
	n := &Notebook{db: db}
	err = db.Update(func(tx *bolt.Tx) error {
		for _, key := range [][]byte{meta, notes, revisions, events, eventRevisions, drafts, reviews, selections} {
			if _, err := tx.CreateBucketIfNotExists(key); err != nil {
				return err
			}
		}
		b := tx.Bucket(meta)
		n.id = string(b.Get([]byte("id")))
		if n.id == "" {
			n.id = rand.Text()
			return b.Put([]byte("id"), []byte(n.id))
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return n, nil
}

func (n *Notebook) Close() error {
	return n.db.Close()
}

func (n *Notebook) manifest() (cloud.Manifest, error) {
	m := cloud.Manifest{Workspace: n.id, Notes: map[string]string{}, EventRevisions: map[string]string{}}
	err := n.db.View(func(tx *bolt.Tx) error {
		if err := tx.Bucket(revisions).ForEach(func(k, v []byte) error {
			m.Notes[string(k)] = string(v)
			return nil
		}); err != nil {
			return err
		}
		return tx.Bucket(eventRevisions).ForEach(func(k, v []byte) error {
			m.EventRevisions[string(k)] = string(v)
			return nil
		})
	})
	return m, err
}

type Note struct {
	Content  string `json:"content"`
	Revision string `json:"revision"`
}

func (n *Notebook) read(name string) (Note, error) {
	if err := store.ValidateNotePath(name); err != nil {
		return Note{}, err
	}
	var result Note
	err := n.db.View(func(tx *bolt.Tx) error {
		key := []byte(name)
		rev := tx.Bucket(revisions).Get(key)
		if rev == nil {
			return fs.ErrNotExist
		}
		result = Note{string(tx.Bucket(notes).Get(key)), string(rev)}
		return nil
	})
	return result, err
}

// An empty base means create only. Both transports use the same transaction.
func (n *Notebook) change(name, base string, next *string) (string, error) {
	rev, _, err := n.changeWithEvent(name, base, next, nil)
	return rev, err
}

func (n *Notebook) changeWithEvent(name, base string, next, summary *string) (string, string, error) {
	if err := store.ValidateNotePath(name); err != nil {
		return "", "", err
	}
	if next != nil {
		if len(*next) > cloud.MaxNoteBytes {
			return "", "", errSize
		}
		if !utf8.ValidString(*next) {
			return "", "", store.ErrNote
		}
	}
	var rev, eventID string
	err := n.db.Update(func(tx *bolt.Tx) error {
		index, data, key := tx.Bucket(revisions), tx.Bucket(notes), []byte(name)
		if string(index.Get(key)) != base || (next == nil && base == "") {
			return errStale
		}
		if next == nil {
			if err := data.Delete(key); err != nil {
				return err
			}
			for _, bucket := range [][]byte{events, eventRevisions} {
				if err := tx.Bucket(bucket).Delete(key); err != nil {
					return err
				}
			}
			return index.Delete(key)
		}
		if base == "" {
			if err := checkNewPath(index, name); err != nil {
				return err
			}
		}
		result, err := saveRevision(tx, key, *next, summary, nil)
		rev, eventID = result.Revision, result.EventID
		return err
	})
	return rev, eventID, err
}

// The caller checks the base revision or maps the reviewed range in this same
// transaction. Every accepted edit uses the ordinary timeline and undo path.
func saveRevision(tx *bolt.Tx, key []byte, next string, summary *string, edit *collab.EditRange) (revisionResult, error) {
	var result revisionResult
	data := tx.Bucket(notes)
	if summary != nil {
		before := string(data.Get(key))
		if before != next {
			ev := collab.New(collab.Event{
				Kind: collab.KindUpdate, Author: collab.AuthorAgent, Summary: *summary,
				Before: before, After: next, Edit: edit,
			})
			if _, err := appendEvents(tx, key, []collab.Event{ev}); err != nil {
				return result, err
			}
			result.EventID = ev.ID
		}
	}
	result.Revision = cloud.Revision(next)
	if err := data.Put(key, []byte(next)); err != nil {
		return result, err
	}
	return result, tx.Bucket(revisions).Put(key, []byte(result.Revision))
}

func checkNewPath(index *bolt.Bucket, name string) error {
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if index.Get([]byte(dir)) != nil {
			return errShape
		}
	}
	prefix := []byte(name + "/")
	if k, _ := index.Cursor().Seek(prefix); bytes.HasPrefix(k, prefix) {
		return errShape
	}
	return nil
}
