package store

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrPath     = errors.New("Choose a visible path inside the notes folder without symbolic links")
	ErrNote     = errors.New("Choose a UTF-8 Markdown (.md) file")
	ErrConflict = errors.New("Another app changed this note on disk")
)

type Store struct {
	root     *os.Root
	mu       sync.Mutex
	onWrite  func(path, text string)
	onDelete func(path string)
}

// SetChangeHooks registers callbacks invoked synchronously under Store's lock
// whenever Mu itself creates, saves, applies, or removes a note.
func (s *Store) SetChangeHooks(onWrite func(path, text string), onDelete func(path string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onWrite, s.onDelete = onWrite, onDelete
}

func Open(dir string) (*Store, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	s := &Store{root: root}
	if err := s.recoverCaseRename(); err != nil {
		root.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Dir() string  { return s.root.Name() }
func (s *Store) Close() error { return s.root.Close() }

func isNote(name string) bool { return strings.EqualFold(path.Ext(name), ".md") }

func validPath(name string) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("%w: %q", ErrPath, name)
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("%w: %s", ErrPath, part)
		}
	}
	return nil
}

func ValidateNotePath(name string) error {
	if err := validPath(name); err != nil {
		return err
	}
	if !isNote(name) {
		return ErrNote
	}
	return nil
}

// os.Root also enforces confinement if a path changes between validation and use.
func (s *Store) check(name string) error {
	if err := validPath(name); err != nil {
		return err
	}
	var prefix string
	for part := range strings.SplitSeq(name, "/") {
		prefix = path.Join(prefix, part)
		info, err := s.root.Lstat(prefix)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrPath, prefix)
		}
	}
	return nil
}

func (s *Store) entryInfo(name string) (fs.FileInfo, error) {
	if err := s.check(name); err != nil {
		return nil, err
	}
	info, err := s.root.Lstat(name)
	if err == nil && !info.IsDir() && !(info.Mode().IsRegular() && isNote(name)) {
		return nil, ErrNote
	}
	return info, err
}

// NotePath returns the absolute native path of an existing note in this workspace.
func (s *Store) NotePath(name string) (string, error) {
	info, err := s.entryInfo(name)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", ErrNote
	}
	return filepath.Join(s.Dir(), filepath.FromSlash(name)), nil
}

// StatNote returns file metadata for an existing Markdown note without reading its contents.
func (s *Store) StatNote(name string) (fs.FileInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.entryInfo(name)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, ErrNote
	}
	return info, nil
}

func (s *Store) Read(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(name)
}

func (s *Store) read(name string) (string, error) {
	info, err := s.entryInfo(name)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", ErrNote
	}
	b, err := s.root.ReadFile(name)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", ErrNote
	}
	return string(b), nil
}

const maxImageBytes = 32 << 20

// ReadImage opens a regular attachment inside this workspace.
func (s *Store) ReadImage(name string) ([]byte, error) {
	if err := s.check(name); err != nil {
		return nil, err
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
	default:
		return nil, errors.New("Unsupported image format")
	}
	info, err := s.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxImageBytes {
		return nil, errors.New("Could not read the image")
	}
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if len(data) > maxImageBytes {
		return nil, errors.New("Image exceeds 32 MiB")
	}
	return data, err
}

func writeAndClose(f *os.File, text string) error {
	_, err := f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (s *Store) Create(name, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(name); err != nil {
		return err
	}
	if !isNote(name) || !utf8.ValidString(text) {
		return ErrNote
	}
	return s.create(name, text)
}

const untitled = "Untitled"

const NewNoteBody = "# "

// CreateUntitled reserves a Markdown file with an empty title without replacing an existing note.
func (s *Store) CreateUntitled(dir string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if dir != "." {
		if err := s.check(dir); err != nil {
			return Entry{}, err
		}
	}
	for n := 1; ; n++ {
		base := untitled
		if n > 1 {
			base = fmt.Sprintf("%s %d", untitled, n)
		}
		name := path.Join(dir, base+".md")
		if err := s.create(name, NewNoteBody); errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return Entry{}, err
		}
		info, err := s.root.Stat(name)
		if err != nil {
			return Entry{}, err
		}
		entry := Entry{Path: name, Modified: info.ModTime()}
		entry.index(NewNoteBody)
		return entry, nil
	}
}

func (s *Store) create(name, text string) error {
	f, err := s.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := writeAndClose(f, text); err != nil {
		return errors.Join(err, s.root.Remove(name))
	}
	if s.onWrite != nil {
		s.onWrite(name, text)
	}
	return nil
}

func (s *Store) Mkdir(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(name); err != nil {
		return err
	}
	return s.root.Mkdir(name, 0o755)
}

// Save only replaces the version this editor opened or last saved.
func (s *Store) Save(name, previous, text string) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(name, previous, text)
}

func (s *Store) save(name, previous, text string) (time.Time, error) {
	info, err := s.entryInfo(name)
	if err != nil {
		return time.Time{}, err
	}
	if info.IsDir() || !utf8.ValidString(text) {
		return time.Time{}, ErrNote
	}
	tmp := path.Join(path.Dir(name), ".mu-"+rand.Text())
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return time.Time{}, err
	}
	defer s.root.Remove(tmp)
	if err := f.Chmod(info.Mode().Perm()); err != nil {
		f.Close()
		return time.Time{}, err
	}
	if err := writeAndClose(f, text); err != nil {
		return time.Time{}, err
	}
	stamp, err := s.root.Stat(tmp)
	if err != nil {
		return time.Time{}, err
	}
	current, err := s.read(name)
	if err != nil {
		return time.Time{}, err
	}
	if current != previous && current != text {
		return time.Time{}, ErrConflict
	}
	if err := s.root.Rename(tmp, name); err != nil {
		return time.Time{}, err
	}
	if s.onWrite != nil {
		s.onWrite(name, text)
	}
	return stamp.ModTime(), nil
}

// RenameUntitled names an untitled note in its existing folder.
func (s *Store) RenameUntitled(oldName, title string) (string, error) {
	if !IsUntitled(oldName) {
		return oldName, nil
	}
	if err := ValidateNotePath(oldName); err != nil {
		return oldName, err
	}
	base := sanitizeTitleFilename(title)
	if base == "" {
		return oldName, nil
	}
	for n := 1; ; n++ {
		name := base + ".md"
		if n > 1 {
			name = fmt.Sprintf("%s %d.md", base, n)
		}
		dest := path.Join(path.Dir(oldName), name)
		err := s.Rename(oldName, dest)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return oldName, err
		}
		return dest, nil
	}
}

func sanitizeTitleFilename(title string) string {
	title = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("/\\:*?\"<>|", r) {
			return -1
		}
		return r
	}, title)
	trim := func(r rune) bool { return r == '.' || unicode.IsSpace(r) }
	title = strings.TrimFunc(title, trim)
	runes := 0
	for i, r := range title {
		if runes == 80 || i+utf8.RuneLen(r) > 120 {
			title = title[:i]
			break
		}
		runes++
	}
	title = strings.TrimFunc(title, trim)
	first, _, _ := strings.Cut(title, ".")
	first = strings.ToUpper(strings.TrimSpace(first))
	switch first {
	case "CON", "PRN", "AUX", "NUL":
		return ""
	}
	if len(first) == 4 && (strings.HasPrefix(first, "COM") || strings.HasPrefix(first, "LPT")) && first[3] >= '1' && first[3] <= '9' {
		return ""
	}
	return title
}

func (s *Store) Rename(oldName, newName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.entryInfo(oldName)
	if err != nil {
		return err
	}
	if err := s.check(newName); err != nil {
		return err
	}
	if !info.IsDir() && !isNote(newName) {
		return ErrNote
	}
	if oldName == newName {
		return nil
	}
	if dest, err := s.root.Lstat(newName); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		if os.SameFile(info, dest) && strings.EqualFold(oldName, newName) {
			// A case-insensitive lookup can find the old spelling. Two real
			// names for the same inode are separate entries and must not merge.
			siblings, err := fs.ReadDir(s.root.FS(), path.Dir(newName))
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(siblings, func(d fs.DirEntry) bool { return d.Name() == path.Base(newName) }) {
				return s.renameCase(oldName, newName)
			}
		}
		return fmt.Errorf("%s: %w", newName, fs.ErrExist)
	}
	return s.root.Rename(oldName, newName)
}

func (s *Store) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := s.entryInfo(name)
	if err != nil {
		return err
	}
	if info.IsDir() {
		var visible []string
		if err := fs.WalkDir(s.root.FS(), name, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if strings.HasPrefix(d.Name(), ".") || (!d.IsDir() && (!d.Type().IsRegular() || !isNote(p))) {
				return fmt.Errorf("Move %s out of the folder before deleting it", p)
			}
			visible = append(visible, p)
			return nil
		}); err != nil {
			return err
		}
		for _, p := range slices.Backward(visible) {
			if err := s.root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	return s.root.Remove(name)
}
