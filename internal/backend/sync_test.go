package backend_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type device struct {
	files *store.Store
	state string
	c     *cloud.Client
}

func newDevice(t *testing.T, url string) device {
	t.Helper()
	s, err := store.Open(t.TempDir())
	must(t, err)
	t.Cleanup(func() { s.Close() })
	c, err := cloud.NewClient(url, "test")
	must(t, err)
	return device{s, filepath.Join(t.TempDir(), "sync.db"), c}
}
func (d device) sync(t *testing.T) cloud.Result {
	t.Helper()
	res, err := d.c.Sync(t.Context(), d.files, d.state)
	must(t, err)
	return res
}
func (d device) expect(t *testing.T, name, body string) {
	t.Helper()
	got, err := d.files.Read(name)
	must(t, err)
	if got != body {
		t.Fatalf("%s = %q, want %q", name, got, body)
	}
}
func (d device) edit(t *testing.T, name, old, next string) {
	t.Helper()
	_, err := d.files.Save(name, old, next)
	must(t, err)
}

func TestSyncBetweenWorkspaces(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	const name = "文档/one #1%.MD"
	must(t, a.files.Mkdir("文档"))
	must(t, a.files.Create(name, ""))
	must(t, os.WriteFile(filepath.Join(a.files.Dir(), "photo.png"), []byte("attachment"), 0600))
	must(t, os.WriteFile(filepath.Join(a.files.Dir(), ".private.md"), []byte("hidden"), 0600))
	if res := a.sync(t); res.Pushed != 1 {
		t.Fatal(res)
	}
	b.sync(t)
	b.expect(t, name, "")
	a.edit(t, name, "", "A")
	b.edit(t, name, "", "B")
	a.sync(t)
	r := b.sync(t)
	if len(r.Copies) != 1 || r.Pushed != 1 || r.Pulled != 1 {
		t.Fatal(r)
	}
	b.expect(t, name, "A")
	a.sync(t)
	a.expect(t, r.Copies[0], "B")
	if stable := a.sync(t); stable.Pushed+stable.Pulled != 0 {
		t.Fatal(stable)
	}
	must(t, a.files.Delete(name))
	b.edit(t, name, "A", "offline")
	a.sync(t)
	b.sync(t)
	a.sync(t)
	a.expect(t, name, "offline")
	must(t, a.files.Delete(name))
	b.edit(t, name, "offline", "survivor")
	b.sync(t)
	a.sync(t)
	a.expect(t, name, "survivor")
	must(t, b.files.Rename(name, "文档/moved.md"))
	b.sync(t)
	a.sync(t)
	a.expect(t, "文档/moved.md", "survivor")
	if _, err := a.files.Read(name); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	must(t, b.files.Delete("文档/moved.md"))
	b.sync(t)
	a.sync(t)
	if _, err := a.files.Read("文档/moved.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSyncProtectsLocalNotesOnFailure(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	d := newDevice(t, server.URL)
	must(t, d.files.Create("one.md", "mine"))
	d.sync(t)
	wrong, err := cloud.NewClient(server.URL, "wrong")
	must(t, err)
	if _, err := wrong.Sync(context.Background(), d.files, d.state); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
	server.Close()
	d.edit(t, "one.md", "mine", "offline")
	if _, err := d.c.Sync(t.Context(), d.files, d.state); err == nil {
		t.Fatal("offline sync succeeded")
	}
	d.expect(t, "one.md", "offline")
}

func TestLocalApplyChecksRevisionAndPath(t *testing.T) {
	s, err := store.Open(t.TempDir())
	must(t, err)
	defer s.Close()
	before, dirty, next := "old", "changed locally", "remote"
	must(t, s.Create("one.md", dirty))
	for _, target := range []*string{&next, nil} {
		if err := s.ApplyNote("one.md", &before, target); !errors.Is(err, store.ErrConflict) {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"../one.md", ".private.md", "attachment.png"} {
		if err := s.ApplyNote(name, nil, &next); err == nil {
			t.Fatal(name)
		}
	}
	got, err := s.Read("one.md")
	must(t, err)
	if got != dirty {
		t.Fatal(got)
	}
}

func TestDeletedConflictCopyIsNotReused(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	must(t, a.files.Create("work.md", "base"))
	a.sync(t)
	b.sync(t)
	a.edit(t, "work.md", "base", "first")
	b.edit(t, "work.md", "base", "mine")
	a.sync(t)
	first := b.sync(t).Copies[0]
	a.sync(t)
	must(t, a.files.Delete(first))
	a.edit(t, "work.md", "first", "second")
	a.sync(t)
	b.edit(t, "work.md", "first", "mine")
	res := b.sync(t)
	if len(res.Copies) != 1 || res.Copies[0] == first {
		t.Fatal(res)
	}
	a.sync(t)
	a.expect(t, res.Copies[0], "mine")
	a.expect(t, "work.md", "second")
}
