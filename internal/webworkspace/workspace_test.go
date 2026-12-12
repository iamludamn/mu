//go:build !js

package webworkspace

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/webmodel"
)

type testSecrets map[string][]byte

func (v testSecrets) Get(k string) ([]byte, error) {
	if secret, ok := v[k]; ok {
		return secret, nil
	}
	return nil, os.ErrNotExist
}
func (v testSecrets) Set(k string, value []byte) error { v[k] = value; return nil }
func (v testSecrets) Delete(k string) error            { delete(v, k); return nil }

func openTestWorkspace(t *testing.T, dir, config, setup string, secrets credentials) *Workspace {
	t.Helper()
	w, err := openWorkspace(dir, false, config, setup, secrets)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

func waitWorkspace(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("workspace operation timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func testServer(t *testing.T) string {
	t.Helper()
	n, err := backend.Open(filepath.Join(t.TempDir(), "cloud.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	s := httptest.NewServer(n.Handler("test-token"))
	t.Cleanup(s.Close)
	return s.URL
}

func TestExternalEditsWaitForDirtyTabsAndRespectFrozenReview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.md")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	w := openTestWorkspace(t, dir, t.TempDir(), "", testSecrets{})
	start := w.State().Files
	w.EditContext(webmodel.EditContext{Client: "left", Seq: 2, Path: "note.md", Dirty: true})
	w.EditContext(webmodel.EditContext{Client: "left", Seq: 1})
	w.EditContext(webmodel.EditContext{Client: "right", Seq: 1, Path: "note.md", Dirty: false})
	if err := os.WriteFile(path, []byte("external version"), 0600); err != nil {
		t.Fatal(err)
	}
	recorded, err := w.refreshFiles()
	if err != nil || recorded || w.State().Files == start {
		t.Fatalf("dirty watcher: %v %v", recorded, err)
	}
	w.EditContext(webmodel.EditContext{Client: "left", Seq: 3, Path: "note.md"})
	recorded, err = w.refreshFiles()
	if err != nil || !recorded {
		t.Fatalf("clean watcher: %v %v", recorded, err)
	}
	first, _ := w.Timelines.Events("note.md")
	if len(first) != 1 || first[0].Before != "old" || first[0].After != "external version" {
		t.Fatal(first)
	}
	w.EditContext(webmodel.EditContext{Client: "right", Seq: 2, Path: "note.md", Frozen: first[0].ID})
	if err := os.WriteFile(path, []byte("second external version"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshFiles(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Files.Save("note.md", "second external version", "from Mu"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.refreshFiles(); err != nil {
		t.Fatal(err)
	}
	ev, _ := w.Timelines.Events("note.md")
	if len(ev) != 2 || ev[1].Before != "external version" || ev[1].After != "second external version" {
		t.Fatal(ev)
	}
}

func TestWebWorkspaceActuallySyncsAndProtectsDrafts(t *testing.T) {
	server := testServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.md"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	credentials := testSecrets{}
	w := openTestWorkspace(t, dir, t.TempDir(), "", credentials)
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 1, Path: "note.md", Dirty: true})
	warn, err := w.Connect(server, "test-token")
	if err != nil || warn != "" {
		t.Fatalf("connect: %s %v", warn, err)
	}
	waitWorkspace(t, func() bool { return strings.HasPrefix(w.State().Cloud.Status, "Waiting") })
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 2, Path: "note.md"})
	waitWorkspace(t, func() bool { return strings.Contains(w.State().Cloud.Status, "1 uploaded") })
	peer, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	state := filepath.Join(t.TempDir(), "peer.db")
	client, err := cloud.NewClient(server, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Sync(t.Context(), peer, state); err != nil {
		t.Fatal(err)
	}
	if _, err := peer.Save("note.md", "first", "peer edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Sync(t.Context(), peer, state); err != nil {
		t.Fatal(err)
	}
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 3, Path: "note.md", Dirty: true})
	w.RequestSync()
	waitWorkspace(t, func() bool { return strings.HasPrefix(w.State().Cloud.Status, "Waiting") })
	if text, _ := w.Files.Read("note.md"); text != "first" {
		t.Fatalf("overwrote the dirty tab: %q", text)
	}
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 4, Path: "note.md"})
	waitWorkspace(t, func() bool { return strings.Contains(w.State().Cloud.Status, "1 downloaded") })
	if text, _ := w.Files.Read("note.md"); text != "peer edit" {
		t.Fatal(text)
	}
	if err := w.Save(store.Session{Current: "note.md", ZoomStep: 2}); err != nil {
		t.Fatal(err)
	}
	if s := w.Bootstrap().Session; s.CloudURL != server || s.ZoomStep != 2 {
		t.Fatal(s)
	}
	if err := w.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := w.Save(store.Session{CloudURL: server, Current: "note.md", ZoomStep: 2}); err != nil {
		t.Fatal(err)
	}
	if b := w.Bootstrap(); b.Session.CloudURL != "" || b.State.Cloud.Connected || len(credentials) != 0 {
		t.Fatal(b)
	}
}

func TestFilesSetupConsumedOnlyAfterMatchingConnection(t *testing.T) {
	server := testServer(t)
	dir := t.TempDir()
	setup := filepath.Join(dir, "mu-sync.json")
	writeSetup := func(endpoint string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"server": endpoint, "token": "test-token"})
		if err := os.WriteFile(setup, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeSetup(server)
	credentials := testSecrets{}
	w := openTestWorkspace(t, filepath.Join(dir, "notes"), t.TempDir(), setup, credentials)
	if _, err := os.Stat(setup); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if b := w.Bootstrap(); b.Session.CloudURL != server || !b.State.Cloud.Connected {
		t.Fatal(b)
	}
	writeSetup("https://unrelated.example")
	w.ImportSetup()
	if _, err := os.Stat(setup); err != nil {
		t.Fatal(err)
	}
	if b := w.Bootstrap(); b.Session.CloudURL != server {
		t.Fatal(b)
	}
	writeSetup(server)
	w.ImportSetup()
	if _, err := os.Stat(setup); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestSyncErrorIsVisibleOnThePage(t *testing.T) {
	w := openTestWorkspace(t, t.TempDir(), t.TempDir(), "", testSecrets{})
	if _, err := w.Connect(testServer(t), "incorrect-test-token"); err != nil {
		t.Fatal(err)
	}
	waitWorkspace(t, func() bool {
		c := w.State().Cloud
		return strings.Contains(c.Notice, "401") && c.Notice == c.Status
	})
}

func TestShareWaitsForSavedRevisionAndRejectsPendingEdits(t *testing.T) {
	w := openTestWorkspace(t, t.TempDir(), t.TempDir(), "", testSecrets{})
	const path = "中文 空格.md"
	if err := w.Files.Create(path, "draft"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SyncNow(t.Context(), path); err == nil {
		t.Fatal("shared while disconnected")
	}
	server := testServer(t)
	if _, err := w.Connect(server, "test-token"); err != nil {
		t.Fatal(err)
	}
	if rev, err := w.SyncNow(t.Context(), path); err != nil || rev.Endpoint != server || rev.Revision != cloud.Revision("draft") {
		t.Fatalf("initial share: %q %v", rev, err)
	}
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 1, Path: path, Dirty: true})
	if _, err := w.SyncNow(t.Context(), path); err == nil {
		t.Fatal("shared with dirty editor")
	}
	if _, err := w.Files.Save(path, "draft", "flushed"); err != nil {
		t.Fatal(err)
	}
	w.EditContext(webmodel.EditContext{Client: "editor", Seq: 2, Path: path})
	if rev, err := w.SyncNow(t.Context(), path); err != nil || rev.Endpoint != server || rev.Revision != cloud.Revision("flushed") {
		t.Fatalf("share after save: %q %v", rev, err)
	}
	if _, err := w.Files.Save(path, "flushed", "auto"); err != nil {
		t.Fatal(err)
	}
	w.NoteSaved()
	client, err := cloud.NewClient(server, "test-token")
	if err != nil {
		t.Fatal(err)
	}
	waitWorkspace(t, func() bool {
		rev, err := client.NoteRevision(t.Context(), path)
		return err == nil && rev == cloud.Revision("auto")
	})
}
