package backend_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
)

func TestNestedCaseRenameAndConcurrentEdits(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b, fresh := newDevice(t, server.URL), newDevice(t, server.URL), newDevice(t, server.URL)
	const original, final = "old/lower/n.md", "Old/Lower/N.md"
	const body = "title\n\none\n\ntwo\n"
	// A pre-existing nested workspace must continue to sync in both directions.
	must(t, os.MkdirAll(filepath.Join(a.files.Dir(), "old/lower"), 0755))
	must(t, os.WriteFile(filepath.Join(a.files.Dir(), original), []byte(body), 0644))
	must(t, os.WriteFile(filepath.Join(a.files.Dir(), "old/lower/second.md"), []byte("second"), 0644))
	a.sync(t)
	b.sync(t)
	must(t, os.WriteFile(filepath.Join(b.files.Dir(), "old/lower/photo.png"), []byte("attachment"), 0600))
	b.edit(t, original, body, "title\n\none\n\nB\n")
	a.edit(t, original, body, "title\n\nA\n\ntwo\n")
	must(t, a.files.Rename("old", "Old"))
	must(t, a.files.Rename("Old/lower", "Old/Lower"))
	must(t, a.files.Rename("Old/Lower/n.md", final))
	a.sync(t)
	b.sync(t)
	a.sync(t)
	fresh.sync(t)
	for _, d := range []device{a, b, fresh} {
		names, dirs, err := d.files.SyncPaths()
		must(t, err)
		if !slices.Equal(names, []string{final, "Old/Lower/second.md"}) || !slices.Equal(dirs, []string{"Old", "Old/Lower"}) {
			t.Fatalf("disk entries: %v %v", names, dirs)
		}
		d.expect(t, final, "title\n\nA\n\nB\n")
		if r := d.sync(t); r.Pushed+r.Pulled != 0 || len(r.Copies) != 0 {
			t.Fatalf("not stable: %+v", r)
		}
	}
	got, err := os.ReadFile(filepath.Join(b.files.Dir(), "Old/Lower/photo.png"))
	must(t, err)
	if string(got) != "attachment" {
		t.Fatal("attachment changed")
	}

	// Sync conflict copies must remain possible beside legacy notes.
	const other = "Old/Lower/second.md"
	a.edit(t, other, "second", "first writer")
	b.edit(t, other, "second", "second writer")
	a.sync(t)
	result := b.sync(t)
	if len(result.Copies) != 1 || filepath.Dir(result.Copies[0]) != filepath.FromSlash("Old/Lower") {
		t.Fatal(result)
	}
	fresh.sync(t)
	fresh.expect(t, result.Copies[0], "second writer")
	fresh.expect(t, other, "first writer")
}

func TestAmbiguousCaseNamesDoNotTouchEitherSide(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	must(t, a.files.Create("one.md", "A"))
	must(t, b.files.Create("One.md", "B"))
	must(t, b.files.Create("okay.md", "still synced"))
	a.sync(t)
	if _, err := b.c.Sync(t.Context(), b.files, b.state); err == nil {
		t.Fatal("ambiguous names merged")
	}
	a.sync(t)
	a.expect(t, "okay.md", "still synced")
	a.expect(t, "one.md", "A")
	b.expect(t, "One.md", "B")
}

func TestCaseRenameRacingDeletionKeepsSurvivor(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	must(t, a.files.Create("one.md", "retain"))
	a.sync(t)
	b.sync(t)
	must(t, a.files.Rename("one.md", "One.md"))
	must(t, b.files.Delete("one.md"))
	a.sync(t)
	b.sync(t)
	b.expect(t, "One.md", "retain")
	must(t, a.files.Rename("One.md", "ONE.md"))
	must(t, b.files.Delete("One.md"))
	b.sync(t)
	a.sync(t)
	b.sync(t)
	b.expect(t, "ONE.md", "retain")
}

func TestCaseSensitivePairsAndIndependentRename(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "db"))
	must(t, err)
	defer db.Close()
	server := httptest.NewServer(db.Handler("test"))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	sensitive, err := a.files.CaseSensitiveAt(".")
	must(t, err)
	if !sensitive {
		t.Skip("this case checks distinct files on a case-sensitive filesystem")
	}
	must(t, a.files.Create("Note.md", "upper"))
	must(t, a.files.Create("note.md", "lower"))
	must(t, a.files.Create("one.md", "third"))
	a.sync(t)
	b.sync(t)
	must(t, a.files.Rename("one.md", "ONE.md"))
	a.sync(t)
	b.sync(t)
	b.expect(t, "Note.md", "upper")
	b.expect(t, "note.md", "lower")
	b.expect(t, "ONE.md", "third")
	if r := b.sync(t); r.Pushed+r.Pulled != 0 {
		t.Fatalf("not stable: %+v", r)
	}
}

func TestOldServerDefersOnlyOutgoingCaseRename(t *testing.T) {
	db, err := backend.Open(filepath.Join(t.TempDir(), "db"))
	must(t, err)
	defer db.Close()
	var upgraded atomic.Bool
	handler := db.Handler("test")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !upgraded.Load() && r.URL.Path == "/v1/rename" {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	a, b := newDevice(t, server.URL), newDevice(t, server.URL)
	must(t, a.files.Create("work.md", "keep"))
	a.sync(t)
	b.sync(t)
	must(t, a.files.Rename("work.md", "Work.md"))
	must(t, a.files.Create("other.md", "independent"))
	if _, err := a.c.Sync(t.Context(), a.files, a.state); err == nil {
		t.Fatal("missing rename support was not reported")
	}
	b.sync(t)
	b.expect(t, "work.md", "keep")
	b.expect(t, "other.md", "independent")
	upgraded.Store(true)
	a.sync(t)
	b.sync(t)
	names, _, err := b.files.SyncPaths()
	must(t, err)
	if !slices.Equal(names, []string{"Work.md", "other.md"}) {
		t.Fatal(names)
	}
}
