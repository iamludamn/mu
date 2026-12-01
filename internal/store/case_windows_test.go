package store

import (
	"os"
	"path/filepath"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestCaseRenameRecoversStagedDirectory(t *testing.T) {
	config := t.TempDir()
	t.Setenv("AppData", config)
	s := workspace(t)
	must(t, s.Mkdir("drafts"))
	must(t, s.Create("drafts/n.md", "original"))
	must(t, os.WriteFile(filepath.Join(s.Dir(), "drafts", "photo.png"), []byte("attachment"), 0600))
	const stage = ".mu-case-test"
	must(t, s.root.Rename("drafts", stage))
	marker, err := s.workspaceMarker(filepath.Join(config, "Mu"), false)
	must(t, err)
	db, err := bolt.Open(marker+".rename.db", 0600, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket([]byte("pending"))
		if err != nil {
			return err
		}
		for key, value := range map[string]string{"from": "drafts", "to": "Drafts", "stage": stage} {
			if err := b.Put([]byte(key), []byte(value)); err != nil {
				return err
			}
		}
		return nil
	}))
	must(t, db.Close())
	// A different application created a directory while the process was gone.
	must(t, s.Mkdir("Drafts"))
	must(t, s.Create("Drafts/other.md", "other application"))
	if err := s.recoverCaseRename(); err == nil {
		t.Fatal("recovery replaced a competing directory")
	}
	data, err := s.root.ReadFile(stage + "/n.md")
	must(t, err)
	if string(data) != "original" {
		t.Fatal("staged note changed")
	}
	other, err := s.Read("Drafts/other.md")
	must(t, err)
	if other != "other application" {
		t.Fatal("competing note changed")
	}
	must(t, s.Delete("Drafts"))
	reopened, err := Open(s.Dir())
	must(t, err)
	defer reopened.Close()
	names, dirs, err := reopened.SyncPaths()
	must(t, err)
	if len(dirs) != 1 || dirs[0] != "Drafts" || len(names) != 1 || names[0] != "Drafts/n.md" {
		t.Fatal(names, dirs)
	}
	data, err = reopened.root.ReadFile("Drafts/photo.png")
	must(t, err)
	if string(data) != "attachment" {
		t.Fatal("staged attachment changed")
	}
}

func TestCaseRenameChangesExactWindowsEntry(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	s := workspace(t)
	must(t, s.Create("draft.md", "retained"))
	must(t, s.Rename("draft.md", "Draft.md"))
	names, _, err := s.SyncPaths()
	must(t, err)
	if len(names) != 1 || names[0] != "Draft.md" {
		t.Fatal(names)
	}
}
