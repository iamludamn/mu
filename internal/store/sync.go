//go:build !js

package store

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

// SyncPaths lists notes and visible directories with their actual on-disk spellings.
func (s *Store) SyncPaths() (notes, dirs []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.recoverCaseRename(); err != nil {
		return nil, nil, err
	}
	err = fs.WalkDir(s.root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") && d.IsDir() {
			return fs.SkipDir
		}
		if d.IsDir() {
			dirs = append(dirs, name)
		} else if d.Type().IsRegular() && isNote(name) && !strings.HasPrefix(d.Name(), ".") {
			notes = append(notes, name)
		}
		return nil
	})
	return notes, dirs, err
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
		if err := s.root.Remove(name); err != nil {
			return err
		}
		if s.onDelete != nil {
			s.onDelete(name)
		}
		return nil
	}
	_, err = s.save(name, current, *next)
	return err
}

// CaseSensitiveAt probes the nearest existing parent only when the manifest
// contains a pair of paths that require distinct spellings. Case sensitivity
// can differ between volumes and even between directories in one workspace.
func (s *Store) CaseSensitiveAt(dir string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir != "." {
		if err := s.check(dir); err != nil {
			return false, err
		}
	}
	for dir != "." {
		info, err := s.root.Lstat(dir)
		if err == nil && info.IsDir() {
			break
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		dir = path.Dir(dir)
	}
	probe := path.Join(dir, ".mu-case-"+rand.Text())
	f, err := s.root.OpenFile(probe+"a", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	defer s.root.Remove(probe + "a")
	if err := f.Close(); err != nil {
		return false, err
	}
	_, err = s.root.Lstat(probe + "A")
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	return false, err
}
