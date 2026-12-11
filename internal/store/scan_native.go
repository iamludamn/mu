//go:build !js

package store

import (
	"errors"
	"io/fs"
	"strings"
)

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
			e.index(string(data))
		}
		next[name] = e
		return nil
	})
	return next, err
}

// ScanDelta uses the same staleness rules as a local rescan. Placeholder
// entries retain only metadata so the host need not cache a per-tab catalog.
func (s *Store) ScanDelta(known map[string]CatalogStamp) (CatalogDelta, error) {
	previous := make(Catalog, len(known))
	for name, stamp := range known {
		previous[name] = Entry{Path: name, Modified: stamp.Modified, size: stamp.Size, Dir: stamp.Dir}
	}
	next, err := s.Scan(previous)
	if err != nil {
		return CatalogDelta{}, err
	}
	var delta CatalogDelta
	for path := range known {
		if _, ok := next[path]; !ok {
			delta.Removed = append(delta.Removed, path)
		}
	}
	for path, e := range next {
		if old, ok := known[path]; !ok || !old.Modified.Equal(e.Modified) || old.Size != e.size || old.Dir != e.Dir {
			delta.Changed = append(delta.Changed, Indexed(e))
		}
	}
	return delta, nil
}

// WithNoteSnapshot serializes the watcher with Mu's own writes and their
// baseline hooks. A save cannot land between a disk read and its attribution.
func (s *Store) WithNoteSnapshot(visit func(map[string]NoteStamp, func(string) (string, error)) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	stamps := make(map[string]NoteStamp)
	err := fs.WalkDir(s.root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || name == "." {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !isNote(name) {
			return nil
		}
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		stamps[name] = NoteStamp{ModifiedNanos: info.ModTime().UnixNano(), Size: info.Size()}
		return nil
	})
	if err != nil {
		return err
	}
	return visit(stamps, s.read)
}

// NoteStamps takes one metadata-only snapshot for the external-edit watcher.
func (s *Store) NoteStamps() (map[string]NoteStamp, error) {
	var stamps map[string]NoteStamp
	err := s.WithNoteSnapshot(func(next map[string]NoteStamp, _ func(string) (string, error)) error {
		stamps = next
		return nil
	})
	return stamps, err
}
