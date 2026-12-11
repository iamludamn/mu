//go:build !js

// Package webworkspace exposes Mu's native workspace through bounded operations.
// Paths are checked by the same os.Root-backed store as native callers.
package webworkspace

import (
	"encoding/json"
	"fmt"

	"github.com/iamludamn/mu/internal/store"
)

func StoreRPC(files *store.Store, op string, payload json.RawMessage) (any, error) {
	if op == "store.savePatch" {
		var edit store.FinalEdit
		if err := json.Unmarshal(payload, &edit); err != nil {
			return nil, err
		}
		return nil, files.SaveFinalEdit(edit)
	}
	var q store.FileRequest
	if err := json.Unmarshal(payload, &q); err != nil {
		return nil, err
	}
	switch op {
	case "store.scan":
		return files.ScanDelta(q.Known)
	case "store.stamps":
		return files.NoteStamps()
	case "store.read":
		return files.Read(q.Path)
	case "store.image":
		return files.ReadImage(q.Path)
	case "store.paste":
		return files.SavePastedImages(q.Path, q.Images)
	case "store.notePath":
		return files.NotePath(q.Path)
	case "store.save":
		return files.Save(q.Path, q.Previous, q.Text)
	case "store.create":
		return nil, files.Create(q.Path, q.Text)
	case "store.untitled":
		entry, err := files.CreateUntitled(q.Path)
		return store.Indexed(entry), err
	case "store.mkdir":
		return nil, files.Mkdir(q.Path)
	case "store.nameUntitled":
		return files.RenameUntitled(q.Path, q.Text)
	case "store.finishTitle":
		title := store.FirstHeadingTitle(q.Text)
		if title == "" || !store.IsUntitled(q.Path) {
			return q.Path, nil
		}
		return files.RenameUntitled(q.Path, title)
	case "store.rename":
		return nil, files.Rename(q.Path, q.To)
	case "store.delete":
		return nil, files.Delete(q.Path)
	}
	return nil, fmt.Errorf("unknown file operation %q", op)
}
