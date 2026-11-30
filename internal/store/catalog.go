package store

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

type Entry struct {
	Path     string
	Dir      bool
	Modified time.Time
	size     int64
	text     string
}

type Catalog map[string]Entry

func (s *Store) Scan(previous Catalog) (Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(Catalog)
	err := fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if name != "." && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if name == "." || d.Type()&fs.ModeSymlink != 0 || (!d.IsDir() && (!d.Type().IsRegular() || !isNote(name))) {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		e := Entry{Path: name, Dir: d.IsDir(), Modified: info.ModTime(), size: info.Size()}
		old, ok := previous[name]
		if ok && old.Dir == e.Dir && old.Modified.Equal(e.Modified) && old.size == e.size {
			next[name] = old
			return nil
		}
		if !e.Dir {
			data, err := s.root.ReadFile(name)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			e.text = strings.ToLower(string(data))
		}
		next[name] = e
		return nil
	})
	return next, err
}

func (catalog Catalog) Update(name, text string, modified time.Time) {
	e, ok := catalog[name]
	if !ok {
		return
	}
	e.text = strings.ToLower(text)
	e.size = int64(len(text))
	e.Modified = modified
	catalog[name] = e
}

type Order uint8

const (
	ByName Order = iota
	ByModified
)

// Search retains the parents of matching entries so results still form a tree.
func (catalog Catalog) Search(query string, order Order) []Entry {
	query = strings.ToLower(strings.TrimSpace(query))
	var found []Entry
	if query == "" {
		for _, e := range catalog {
			found = append(found, e)
		}
	} else {
		seen := make(map[string]bool)
		for name, e := range catalog {
			if !strings.Contains(strings.ToLower(name), query) && !strings.Contains(e.text, query) {
				continue
			}
			for p := name; p != "." && !seen[p]; p = path.Dir(p) {
				found = append(found, catalog[p])
				seen[p] = true
			}
		}
	}
	slices.SortFunc(found, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		if order == ByModified && !a.Modified.Equal(b.Modified) {
			return b.Modified.Compare(a.Modified)
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path)), strings.Compare(a.Path, b.Path))
	})
	return found
}
