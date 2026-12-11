//go:build !js

package webworkspace

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/store"
)

func TestFileOperationsShareNativeWorkspace(t *testing.T) {
	dir := t.TempDir()
	files, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	call := func(op string, q store.FileRequest, want error) any {
		t.Helper()
		body, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		out, err := StoreRPC(files, "store."+op, body)
		if !errors.Is(err, want) {
			t.Fatalf("%s: got %v, want %v", op, err, want)
		}
		return out
	}
	call("mkdir", store.FileRequest{Path: "notes"}, nil)
	const path = "notes/Untitled.md"
	entry := call("untitled", store.FileRequest{Path: "notes"}, nil).(store.IndexedEntry)
	if entry.Path != path {
		t.Fatal(entry)
	}
	text := "# 中文\n" + strings.Repeat("a", 2300) + "deep-search"
	call("save", store.FileRequest{Path: path, Previous: store.NewNoteBody, Text: text}, nil)
	call("save", store.FileRequest{Path: path, Previous: store.NewNoteBody, Text: "stale"}, store.ErrConflict)
	delta := call("scan", store.FileRequest{}, nil).(store.CatalogDelta)
	known := make(map[string]store.CatalogStamp)
	for _, e := range delta.Changed {
		known[e.Path] = store.CatalogStamp{Modified: e.Modified, Dir: e.Dir, Size: e.Size}
		if e.Path == path && (e.IndexedTitle != "中文" || !strings.Contains(e.SearchText, "deep-search")) {
			t.Fatalf("bad search index for %s", path)
		}
	}
	if len(known) != 2 {
		t.Fatalf("unexpected catalog: %v", known)
	}
	delta = call("scan", store.FileRequest{Known: known}, nil).(store.CatalogDelta)
	if len(delta.Changed)+len(delta.Removed) != 0 {
		t.Fatalf("unchanged files sent again: %v", delta)
	}
	absolute := call("notePath", store.FileRequest{Path: path}, nil).(string)
	if absolute != filepath.Join(files.Dir(), filepath.FromSlash(path)) {
		t.Fatal(absolute)
	}
	refs := call("paste", store.FileRequest{Path: path, Images: []store.PastedImage{{Data: []byte("png"), Format: "png"}}}, nil).([]string)
	if image := call("image", store.FileRequest{Path: "notes/" + refs[0]}, nil).([]byte); string(image) != "png" {
		t.Fatal(image)
	}
	if err := os.WriteFile(absolute, []byte("outside edit"), 0600); err != nil {
		t.Fatal(err)
	}
	call("save", store.FileRequest{Path: path, Previous: text, Text: "local edit"}, store.ErrConflict)
	if got := call("read", store.FileRequest{Path: path}, nil); got != "outside edit" {
		t.Fatal(got)
	}
	name := call("nameUntitled", store.FileRequest{Path: path, Text: "中文"}, nil).(string)
	if name != "notes/中文.md" {
		t.Fatal(name)
	}
	call("rename", store.FileRequest{Path: name, To: "moved.md"}, nil)
	call("delete", store.FileRequest{Path: "moved.md"}, nil)
	call("read", store.FileRequest{Path: "moved.md"}, fs.ErrNotExist)
	call("read", store.FileRequest{Path: "../outside.md"}, store.ErrPath)
	call("create", store.FileRequest{Path: ".private/file.md"}, store.ErrPath)
}

func TestWatcherSnapshot(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	if err := files.Create("watch.md", "短"); err != nil {
		t.Fatal(err)
	}
	stamps, err := StoreRPC(files, "store.stamps", json.RawMessage("{}"))
	if err != nil {
		t.Fatal(err)
	}
	got := stamps.(map[string]store.NoteStamp)
	if len(got) != 1 || got["watch.md"].Size != int64(len("短")) || got["watch.md"].ModifiedNanos == 0 {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(files.Dir(), "watch.md"), []byte("changed outside"), 0600); err != nil {
		t.Fatal(err)
	}
	next, err := files.NoteStamps()
	if err != nil || next["watch.md"] == got["watch.md"] {
		t.Fatalf("%v, %v", next, err)
	}
}
