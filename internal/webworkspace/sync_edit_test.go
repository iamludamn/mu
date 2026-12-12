//go:build !js

package webworkspace

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/webmodel"
)

// Interleave typing with a real backend commit, before the HTTP response
// reaches the editor. There is only one writer to this note.
func TestTypingDuringSyncDoesNotConflictWithOwnSave(t *testing.T) {
	for _, stage := range []string{"upload", "events", "download"} {
		t.Run(stage, func(t *testing.T) {
			const name = "笔记.md"
			const base = "初稿"
			const first = "初稿一"
			const latest = "初稿一二"
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, name), []byte(base), 0600); err != nil {
				t.Fatal(err)
			}
			db, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			w := openTestWorkspace(t, dir, t.TempDir(), "", testSecrets{})
			handler := db.Handler("test-token")
			var armed atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				hit := (stage == "upload" && r.Method == "PUT") ||
					(stage == "events" && r.URL.Path == "/v1/events") ||
					(stage == "download" && r.URL.Path == "/v1/note" && r.Method == "GET")
				if !hit || r.URL.Query().Get("path") != name || !armed.CompareAndSwap(true, false) {
					handler.ServeHTTP(rw, r)
					return
				}
				if stage == "events" {
					http.Error(rw, "events unavailable", 503)
					return
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, r)
				w.EditContext(webmodel.EditContext{Client: "editor", Seq: 1, Path: name, Dirty: true})
				rw.WriteHeader(rec.Code)
				rw.Write(rec.Body.Bytes())
			}))
			defer server.Close()
			if _, err := w.Connect(server.URL, "test-token"); err != nil {
				t.Fatal(err)
			}
			sync := func() {
				t.Helper()
				if _, err := w.SyncNow(t.Context(), ""); err != nil {
					t.Fatal(err)
				}
			}
			waitWorkspace(t, func() bool { return strings.Contains(w.State().Cloud.Status, "1 uploaded") })
			if stage == "download" {
				req := httptest.NewRequest("PUT", "/v1/note?path="+url.QueryEscape(name), strings.NewReader(first))
				req.Header.Set("Authorization", "Bearer test-token")
				req.Header.Set("If-Match", `"`+cloud.Revision(base)+`"`)
				res := httptest.NewRecorder()
				handler.ServeHTTP(res, req)
				if res.Code != 204 {
					t.Fatal(res.Code)
				}
			} else if _, err := w.Files.Save(name, base, first); err != nil {
				t.Fatal(err)
			}
			if stage == "events" {
				if _, err := w.Timelines.Append(name, collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Body: "comment", Quote: first}); err != nil {
					t.Fatal(err)
				}
			}
			armed.Store(true)
			_, err = w.SyncNow(t.Context(), "")
			if armed.Load() {
				t.Fatal("did not intercept sync")
			}
			if stage == "events" && err == nil {
				t.Fatal("missing events error")
			}
			if stage == "download" {
				if body, _ := w.Files.Read(name); body != base {
					t.Fatalf("replaced active draft with %q", body)
				}
				w.EditContext(webmodel.EditContext{Client: "editor", Seq: 2, Path: name})
				sync()
				if body, _ := w.Files.Read(name); body != first {
					t.Fatal(body)
				}
				return
			}
			if _, err := w.Files.Save(name, first, latest); err != nil {
				t.Fatal(err)
			}
			w.EditContext(webmodel.EditContext{Client: "editor", Seq: 2, Path: name})
			sync()
			body, err := w.Files.Read(name)
			names, _, _ := w.Files.SyncPaths()
			if err != nil || body != latest || len(names) != 1 {
				t.Fatalf("after typing: disk=%q, files=%v, err=%v", body, names, err)
			}
			if rev, err := w.SyncNow(t.Context(), name); err != nil || rev.Revision != cloud.Revision(latest) {
				t.Fatalf("cloud did not receive latest: %q %v", rev, err)
			}
			if pending, err := w.Timelines.PendingPush(name); err != nil || len(pending) > 0 {
				t.Fatalf("pending events: %v %v", pending, err)
			}
		})
	}
}
