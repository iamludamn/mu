package backend

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
	bolt "go.etcd.io/bbolt"
)

// Rename all notes affected by a local spelling change in one transaction.
// Readers (including MCP) see either complete spelling even on interruption.
func (n *Notebook) renameHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Mu-Workspace") != n.id {
		apiError(w, errStale)
		return
	}
	var moves map[string]cloud.CaseMove
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&moves); err != nil || len(moves) == 0 {
		http.Error(w, "invalid case renames", http.StatusBadRequest)
		return
	}
	for from, move := range moves {
		if store.ValidateNotePath(from) != nil || store.ValidateNotePath(move.To) != nil || from == move.To || !strings.EqualFold(from, move.To) {
			apiError(w, store.ErrPath)
			return
		}
	}
	err := n.db.Update(func(tx *bolt.Tx) error {
		index, data := tx.Bucket(revisions), tx.Bucket(notes)
		projected := make(map[string]bool)
		err := index.ForEach(func(k, v []byte) error {
			name := string(k)
			if move, ok := moves[name]; ok {
				if string(v) != move.Revision {
					return errStale
				}
				name = move.To
			}
			if projected[name] {
				return errShape
			}
			projected[name] = true
			return nil
		})
		if err != nil {
			return err
		}
		if err := cloud.ValidateCaseMoves(maps.Keys(projected), moves); err != nil {
			return errShape
		}
		for from, move := range moves {
			src, dst := []byte(from), []byte(move.To)
			if index.Get(src) == nil || index.Get(dst) != nil {
				return errStale
			}
			if err := data.Put(dst, slices.Clone(data.Get(src))); err != nil {
				return err
			}
			if err := index.Put(dst, []byte(move.Revision)); err != nil {
				return err
			}
			if err := data.Delete(src); err != nil {
				return err
			}
			if err := index.Delete(src); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
