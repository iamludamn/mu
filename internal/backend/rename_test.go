package backend

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
)

func TestCaseRenameIsAtomicOnStaleOrAmbiguousPaths(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	handler := n.Handler("test")
	body := "some text"
	original := map[string]string{}
	for _, name := range []string{"dir/a.md", "dir/b.md"} {
		rev, err := n.change(name, "", &body)
		if err != nil {
			t.Fatal(err)
		}
		original[name] = rev
	}
	post := func(moves map[string]cloud.CaseMove, status int) {
		t.Helper()
		data, err := json.Marshal(moves)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/v1/rename", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("Mu-Workspace", n.id)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
		m, err := n.manifest()
		if err != nil || !maps.Equal(m.Notes, original) {
			t.Fatalf("partial change: %+v %v", m, err)
		}
	}
	moves := map[string]cloud.CaseMove{
		"dir/a.md": {To: "DIR/a.md", Revision: original["dir/a.md"]},
		"dir/b.md": {To: "DIR/b.md", Revision: "stale"},
	}
	post(moves, http.StatusPreconditionFailed)
	delete(moves, "dir/b.md")
	post(moves, http.StatusConflict)
}

func TestRemoteDirectoryCaseChangeWithLegacyWrites(t *testing.T) {
	n, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	server := httptest.NewServer(n.Handler("test"))
	defer server.Close()
	client, err := cloud.NewClient(server.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	state := filepath.Join(t.TempDir(), "checkpoint")
	write := func(name string, content string) string {
		t.Helper()
		rev, err := n.change(name, "", &content)
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	rev := write("old/n.md", "original")
	if _, err := client.Sync(t.Context(), files, state); err != nil {
		t.Fatal(err)
	}
	write("Old/n.md", "original")
	if _, err := n.change("old/n.md", rev, nil); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		result, err := client.Sync(t.Context(), files, state)
		if err != nil || (i > 0 && result.Pulled+result.Pushed != 0) {
			t.Fatalf("sync %d: %+v %v", i, result, err)
		}
		local, _, err := files.SyncPaths()
		if err != nil || !slices.Equal(local, []string{"Old/n.md"}) {
			t.Fatalf("sync %d: %v %v", i, local, err)
		}
		m, err := n.manifest()
		if err != nil || !maps.Equal(m.Notes, map[string]string{"Old/n.md": rev}) {
			t.Fatalf("sync %d: %+v %v", i, m, err)
		}
	}
	sensitive, err := files.CaseSensitiveAt(".")
	if err != nil {
		t.Fatal(err)
	}
	write("OLD/n.md", "other spelling")
	write("independent.md", "available")
	_, err = client.Sync(t.Context(), files, state)
	if (err == nil) != sensitive {
		t.Fatalf("case sensitive %t: %v", sensitive, err)
	}
	got, err := files.Read("independent.md")
	if err != nil || got != "available" {
		t.Fatalf("%q %v", got, err)
	}
	for name, want := range map[string]string{"Old/n.md": "original", "OLD/n.md": "other spelling"} {
		note, err := n.read(name)
		if err != nil || note.Content != want {
			t.Fatalf("%s: %+v %v", name, note, err)
		}
	}
}
