package backend_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
	"github.com/iamludamn/mu/internal/cloud"
)

func manifestAt(t *testing.T, endpoint string) cloud.Manifest {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint+"/v1/notes", nil)
	must(t, err)
	req.Header.Set("Authorization", "Bearer test")
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer resp.Body.Close()
	var m cloud.Manifest
	must(t, json.NewDecoder(resp.Body).Decode(&m))
	return m
}

func TestCutoverReusesOfflineRevisionsAndAncestors(t *testing.T) {
	n, err := backend.Open(filepath.Join(t.TempDir(), "notes.db"))
	must(t, err)
	defer n.Close()
	old := httptest.NewServer(n.Handler("test"))
	defer old.Close()
	newServer := httptest.NewServer(n.Handler("test"))
	defer newServer.Close()
	sourceID := manifestAt(t, old.URL).Workspace

	first, second := newDevice(t, old.URL), newDevice(t, old.URL)
	const draft = "Saturday\nRiver\nCalm"
	must(t, first.files.Create("trip.md", draft))
	must(t, first.files.Create("removed.md", "obsolete"))
	first.sync(t)
	second.sync(t)
	first.edit(t, "trip.md", draft, "Sunday\nRiver\nCalm")
	second.edit(t, "trip.md", draft, "Saturday\nRiver\nWindy")
	must(t, second.files.Delete("removed.md"))
	second.sync(t)

	// A second, valid server under the wrong workspace must never receive first's edits.
	other, err := backend.Open(filepath.Join(t.TempDir(), "other.db"))
	must(t, err)
	defer other.Close()
	unrelated := httptest.NewServer(other.Handler("test"))
	defer unrelated.Close()
	for _, id := range []string{sourceID, manifestAt(t, unrelated.URL).Workspace} {
		c, err := cloud.NewMigratingClient(unrelated.URL, "test", cloud.Migration{From: old.URL, Workspace: id})
		must(t, err)
		if _, err := c.Sync(t.Context(), first.files, first.state); err == nil {
			t.Fatal("accepted mismatch between configuration, local checkpoint and remote identity")
		}
		if len(manifestAt(t, unrelated.URL).Notes) != 0 {
			t.Fatal("changed the unrelated notebook")
		}
	}

	typo, err := cloud.NewMigratingClient(newServer.URL, "test", cloud.Migration{From: "https://typo.example", Workspace: sourceID})
	must(t, err)
	if _, err := typo.Sync(t.Context(), first.files, first.state); err == nil {
		t.Fatal("accepted a different source URL for a previously synced folder")
	}

	configDir := t.TempDir()
	config := map[string]any{"migration": map[string]string{"from": old.URL, "to": newServer.URL, "workspace": sourceID}}
	config["directory"] = first.files.Dir()
	data, err := json.Marshal(config)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(configDir, "sync.json"), data, 0600))
	must(t, os.WriteFile(filepath.Join(configDir, "sync.token"), []byte("test\n"), 0600))
	profile, err := cloud.LoadConfig(configDir)
	must(t, err)
	oldClient := first.c
	first.c, err = profile.Client()
	must(t, err)
	result := first.sync(t)
	if len(result.Copies) != 0 || result.Pushed != 1 {
		t.Fatalf("cutover lost common ancestor: %v", result)
	}
	first.expect(t, "trip.md", "Sunday\nRiver\nWindy")
	if _, err := first.files.Read("removed.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("cutover resurrected a remotely deleted note")
	}
	if _, err := oldClient.Sync(t.Context(), first.files, first.state); err == nil {
		t.Fatal("a stale profile reconnected to the retired server")
	}

	// Simulate resuming from the identical iPad handoff after interruption.
	delete(config, "directory")
	config["token"] = "test"
	data, err = json.Marshal(config)
	must(t, err)
	path := filepath.Join(configDir, "mu-sync.json")
	must(t, os.WriteFile(path, data, 0600))
	c, _, err := cloud.ReadSetup(path)
	must(t, err)
	first.c = c
	if result := first.sync(t); result.Pushed+result.Pulled != 0 {
		t.Fatalf("repeat cutover was not idempotent: %v", result)
	}
}
