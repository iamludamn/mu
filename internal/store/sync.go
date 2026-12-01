package store

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

// NotePaths enumerates workspace notes without indexing their Markdown.
func (s *Store) NotePaths() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	err := fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && d.IsDir() {
			return fs.SkipDir
		}
		if d.Type().IsRegular() && isNote(name) && !strings.HasPrefix(d.Name(), ".") {
			names = append(names, name)
		}
		return nil
	})
	return names, err
}

// ApplyNote changes one note only if its content still matches the earlier read.
// A nil value means the note is absent. Never delete directories or attachments.
func (s *Store) ApplyNote(name string, previous, next *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ValidateNotePath(name); err != nil {
		return err
	}
	if next != nil && !utf8.ValidString(*next) {
		return ErrNote
	}
	current, err := s.read(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if previous == nil {
		if err == nil {
			return ErrConflict
		}
		if next == nil {
			return nil
		}
		if err := s.root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		return s.create(name, *next)
	}
	if err != nil || current != *previous {
		return ErrConflict
	}
	if next == nil {
		return s.root.Remove(name)
	}
	_, err = s.save(name, current, *next)
	return err
}
