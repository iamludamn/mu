package backend_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
)

func TestLostWriteResponse(t *testing.T) {
	const name = "文稿.md"
	for _, tc := range []struct{ scenario, initial, sent, final string }{
		{"keep typing", "A", "AB", "ABC"},
		{"undo", "A", "AB", "A"},
		{"late commit", "A", "AB", "ABC"},
		{"first upload", "", "AB", "ABC"},
		{"delete then recreate", "A", "", "A"},
		{"another writer", "A", "AB", "ABC"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			db, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
			must(t, err)
			defer db.Close()
			handler := db.Handler("test")
			var drop atomic.Bool
			var stale atomic.Pointer[httptest.ResponseRecorder]
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if (r.Method == "PUT" || r.Method == "DELETE") && drop.Swap(false) {
					if tc.scenario == "late commit" {
						// The retry sees a manifest from just before the first
						// PUT committed. Its conditional write must fail.
						req := httptest.NewRequest("GET", "/v1/notes", nil)
						req.Header.Set("Authorization", "Bearer test")
						snapshot := httptest.NewRecorder()
						handler.ServeHTTP(snapshot, req)
						stale.Store(snapshot)
					}
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, r)
					if rec.Code != 204 {
						t.Errorf("commit: HTTP %d", rec.Code)
					}
					panic(http.ErrAbortHandler) // The server committed, but the client never saw the response.
				}
				if r.URL.Path == "/v1/notes" {
					if snapshot := stale.Swap(nil); snapshot != nil {
						w.Write(snapshot.Body.Bytes())
						return
					}
				}
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			d := newDevice(t, server.URL)
			if tc.initial != "" {
				must(t, d.files.Create(name, tc.initial))
				d.sync(t)
			}
			if tc.sent == "" {
				must(t, d.files.Delete(name))
			} else if tc.initial == "" {
				must(t, d.files.Create(name, tc.sent))
			} else {
				d.edit(t, name, tc.initial, tc.sent)
			}
			drop.Store(true)
			if _, err := d.c.Sync(t.Context(), d.files, d.state); err == nil || drop.Load() {
				t.Fatal("expected a lost response")
			}
			if tc.sent == "" {
				must(t, d.files.Create(name, tc.final))
			} else {
				d.edit(t, name, tc.sent, tc.final)
			}
			if tc.scenario == "late commit" {
				if _, err := d.c.Sync(t.Context(), d.files, d.state); err == nil {
					t.Fatal("stale manifest should fail the conditional write")
				}
			}
			if tc.scenario == "another writer" {
				peer := newDevice(t, server.URL)
				peer.sync(t)
				peer.edit(t, name, tc.sent, "external")
				peer.sync(t)
			}
			// No in-memory knowledge of the upload survives a restart.
			d.c, err = cloud.NewClient(server.URL, "test")
			must(t, err)
			res := d.sync(t)
			if tc.scenario == "another writer" {
				if len(res.Copies) != 1 {
					t.Fatal(res)
				}
				d.expect(t, name, "external")
				d.expect(t, res.Copies[0], tc.final)
				return
			}
			if res.Pulled != 0 || len(res.Copies) != 0 || res.Pushed != 1 {
				t.Fatal(res)
			}
			d.expect(t, name, tc.final)
			rev, err := d.c.NoteRevision(t.Context(), name)
			must(t, err)
			if rev != cloud.Revision(tc.final) {
				t.Fatal("remote did not catch up")
			}
			if res = d.sync(t); res.Pulled+res.Pushed != 0 || len(res.Copies) > 0 {
				t.Fatal(res)
			}
		})
	}
}
