package store

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	bolt "go.etcd.io/bbolt"
	"golang.org/x/sys/windows"
)

// Some Windows filesystems accept a case-only rename but retain the old
// directory entry. Only those filesystems need a two-step rename.
func (s *Store) renameCase(from, to string) error {
	if err := s.root.Rename(from, to); err != nil {
		return err
	}
	done, err := s.hasSpelling(to)
	if err != nil || done {
		return err
	}
	return s.caseJournal(from, to)
}

func (s *Store) hasSpelling(name string) (bool, error) {
	entries, err := fs.ReadDir(s.root.FS(), path.Dir(name))
	return slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == path.Base(name) }), err
}

func (s *Store) recoverCaseRename() error { return s.caseJournal("", "") }

// The workspace's private database locks concurrent recoveries. Save the
// intent before the first hop and remove it only after reading back the exact
// target spelling. The staged note/directory stays on its original volume.
func (s *Store) caseJournal(from, to string) error {
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	marker, err := s.workspaceMarker(filepath.Join(config, "Mu"), false)
	if err != nil {
		return err
	}
	file := marker + ".rename.db"
	if from == "" {
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	db, err := bolt.Open(file, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	key := []byte("pending")
	var pending [3]string
	if err := db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(key); b != nil {
			pending = [3]string{string(b.Get([]byte("from"))), string(b.Get([]byte("to"))), string(b.Get([]byte("stage")))}
		}
		return nil
	}); err != nil {
		return err
	}
	apply := func(p [3]string) error {
		if err := s.finishCaseRename(p[0], p[1], p[2]); err != nil {
			return fmt.Errorf("finishing rename of %q to %q (staged at %q): %w", p[0], p[1], p[2], err)
		}
		return db.Update(func(tx *bolt.Tx) error { return tx.DeleteBucket(key) })
	}
	if pending[0] != "" {
		if err := apply(pending); err != nil {
			return err
		}
	}
	if from == "" || (from == pending[0] && to == pending[1]) {
		return nil
	}
	next := [3]string{from, to, path.Join(path.Dir(from), ".mu-case-"+rand.Text())}
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucket(key)
		if err != nil {
			return err
		}
		for i, k := range []string{"from", "to", "stage"} {
			if err := b.Put([]byte(k), []byte(next[i])); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return apply(next)
}

func (s *Store) finishCaseRename(from, to, stage string) error {
	if !strings.EqualFold(from, to) || path.Base(from) == path.Base(to) ||
		path.Dir(stage) != path.Dir(from) || !strings.HasPrefix(path.Base(stage), ".mu-case-") {
		return ErrPath
	}
	if err := s.check(from); err != nil {
		return err
	}
	if err := s.check(to); err != nil {
		return err
	}
	info, err := s.root.Lstat(stage)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		done, err := s.hasSpelling(to)
		if err != nil || done {
			return err
		}
		exists, err := s.hasSpelling(from)
		if err != nil {
			return err
		}
		if !exists {
			return ErrConflict
		}
		if err := s.moveWithoutReplace(from, stage); err != nil {
			return err
		}
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		return ErrPath
	}
	if err := s.moveWithoutReplace(stage, to); err != nil {
		return err
	}
	done, err := s.hasSpelling(to)
	if err == nil && !done {
		return ErrConflict
	}
	return err
}

// Rename relative to a pinned parent handle and refuse to replace anything
// another application installed at the destination during recovery.
func (s *Store) moveWithoutReplace(from, to string) error {
	parent, err := s.root.Open(path.Dir(from))
	if err != nil {
		return err
	}
	defer parent.Close()
	source, err := windows.NewNTUnicodeString(path.Base(from))
	if err != nil {
		return err
	}
	directory := windows.Handle(parent.Fd())
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: directory, ObjectName: source, Attributes: windows.OBJ_CASE_INSENSITIVE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	var file windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&file, windows.DELETE|windows.SYNCHRONIZE, &attr, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(file)
	name, err := windows.UTF16FromString(path.Base(to))
	if err != nil {
		return err
	}
	// FILE_RENAME_INFORMATION with ReplaceIfExists = FALSE. A component on
	// Windows is at most 255 UTF-16 code units.
	var rename struct {
		Replace uint32
		Root    windows.Handle
		Length  uint32
		Name    [256]uint16
	}
	if len(name) > len(rename.Name) {
		return ErrPath
	}
	rename.Root = directory
	rename.Length = uint32(2 * (len(name) - 1))
	copy(rename.Name[:], name)
	return windows.NtSetInformationFile(file, &status, (*byte)(unsafe.Pointer(&rename)),
		uint32(unsafe.Offsetof(rename.Name))+rename.Length, windows.FileRenameInformation)
}
