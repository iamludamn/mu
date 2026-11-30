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
	"unicode/utf8"
)

var (
	ErrPath     = errors.New("请选择笔记目录内的可见路径，且避开符号链接")
	ErrNote     = errors.New("请选择 UTF-8 编码的 .md 文件")
	ErrConflict = errors.New("磁盘上的笔记已被其他程序修改")
)

type Store struct {
	root *os.Root
	mu   sync.Mutex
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
	return &Store{root: root}, nil
}

func (s *Store) Dir() string  { return s.root.Name() }
func (s *Store) Close() error { return s.root.Close() }

func isNote(name string) bool { return strings.EqualFold(path.Ext(name), ".md") }

// os.Root also enforces confinement if a path changes between validation and use.
func (s *Store) check(name string) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(name)) {
		return fmt.Errorf("%w: %q", ErrPath, name)
	}
	var prefix string
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return fmt.Errorf("%w: %s", ErrPath, part)
		}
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

func (s *Store) Read(name string) (string, error) {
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

// ReadImage opens a regular attachment inside this workspace.
func (s *Store) ReadImage(name string) ([]byte, error) {
	if err := s.check(name); err != nil {
		return nil, err
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
	default:
		return nil, errors.New("不支持的图片格式")
	}
	info, err := s.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	const limit = 32 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("图片无法读取")
	}
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, errors.New("图片超过 32 MiB")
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

const untitled = "未命名笔记"

// CreateUntitled reserves an empty Markdown file without replacing an existing note.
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
		if err := s.create(name, ""); errors.Is(err, fs.ErrExist) {
			continue
		} else if err != nil {
			return Entry{}, err
		}
		info, err := s.root.Stat(name)
		if err != nil {
			return Entry{}, err
		}
		return Entry{Path: name, Modified: info.ModTime()}, nil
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
	current, err := s.Read(name)
	if err != nil {
		return time.Time{}, err
	}
	if current != previous && current != text {
		return time.Time{}, ErrConflict
	}
	if err := s.root.Rename(tmp, name); err != nil {
		return time.Time{}, err
	}
	return stamp.ModTime(), nil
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
				return s.root.Rename(oldName, newName)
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
				return fmt.Errorf("文件夹包含笔记树以外的项目，请先移出 %s", p)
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
