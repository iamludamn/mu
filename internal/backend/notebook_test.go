package backend

import (
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestDatabaseReopenAndConcurrentWriters(t *testing.T) {
	file := filepath.Join(t.TempDir(), "db")
	n, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	id := n.id
	body := "one"
	r, err := n.change("one.md", "", &body)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if n.id != id {
		t.Fatal("workspace identity lost")
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for _, next := range []string{"two", "three"} {
		wg.Go(func() {
			_, err := n.change("one.md", r, &next)
			if err == nil {
				won.Add(1)
			} else if !errors.Is(err, errStale) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d writers won", won.Load())
	}
	if _, err := n.change("one.md", r, nil); !errors.Is(err, errStale) {
		t.Fatal(err)
	}
	if _, err := n.change("one.md/child.md", "", &body); !errors.Is(err, errShape) {
		t.Fatal(err)
	}
	for _, bad := range []string{"../out.md", ".hidden.md", "ok/.hidden/a.md", "img.png"} {
		if _, err := n.change(bad, "", &body); err == nil {
			t.Fatal(bad)
		}
	}
}
