package backend_test

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/iamludamn/mu/internal/backend"
	bolt "go.etcd.io/bbolt"
)

func TestThreeWayOfflineEditsWithLegacyCheckpoint(t *testing.T) {
	n, err := backend.Open(filepath.Join(t.TempDir(), "server.db"))
	must(t, err)
	defer n.Close()
	server := httptest.NewServer(n.Handler("test"))
	defer server.Close()
	a, b, c := newDevice(t, server.URL), newDevice(t, server.URL), newDevice(t, server.URL)
	const name = "共同文档.md"
	const base = "# Plan\r\n\r\ninitial summary\r\n\r\ninitial tasks"
	first := "# Plan\r\n\r\n已读摘要\r\n\r\ninitial tasks"
	second := "# Plan\r\n\r\ninitial summary\r\n\r\nNew tasks"
	want := "# Plan\r\n\r\n已读摘要\r\n\r\nNew tasks"
	must(t, a.files.Create(name, base))
	a.sync(t)
	b.sync(t)
	c.sync(t)
	// v0.12.0 clients know only the common SHA; upgrade with clean files.
	db, err := bolt.Open(b.state, 0600, nil)
	must(t, err)
	must(t, db.Update(func(tx *bolt.Tx) error {
		var key []byte
		if err := tx.ForEach(func(k []byte, _ *bolt.Bucket) error {
			if k[0] == 0 {
				key = append([]byte(nil), k...)
			}
			return nil
		}); err != nil {
			return err
		}
		if key == nil {
			t.Fatal("missing snapshot")
		}
		return tx.DeleteBucket(key)
	}))
	must(t, db.Close())
	b.sync(t)
	a.edit(t, name, base, first)
	b.edit(t, name, base, second)
	a.sync(t)
	if r := b.sync(t); len(r.Copies) != 0 || r.Pushed != 1 || r.Pulled != 1 {
		t.Fatal(r)
	}
	for _, d := range []device{a, b, c} {
		d.sync(t)
		d.expect(t, name, want)
		if r := d.sync(t); r.Pushed+r.Pulled != 0 {
			t.Fatal(r)
		}
	}
	a.edit(t, name, want, "same line, side A")
	b.edit(t, name, want, "same line, side B")
	a.sync(t)
	r := b.sync(t)
	if len(r.Copies) != 1 {
		t.Fatal(r)
	}
	c.sync(t)
	c.expect(t, name, "same line, side A")
	c.expect(t, r.Copies[0], "same line, side B")
}
