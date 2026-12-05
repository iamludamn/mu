package store

import (
	"cmp"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/markdown/parser"
)

type Entry struct {
	Path     string
	Dir      bool
	Modified time.Time
	Excerpt  string
	Preview  string
	title    string
	size     int64
	text     string
}

func (e Entry) Title() string {
	if e.title != "" {
		return e.title
	}
	name := path.Base(e.Path)
	return strings.TrimSuffix(name, path.Ext(name))
}

func IsUntitled(name string) bool {
	base := path.Base(name)
	return isNote(base) && isUntitled(strings.TrimSuffix(base, path.Ext(base)))
}

// FirstHeadingTitle extracts plain text from an ATX H1 on the first line.
func FirstHeadingTitle(body string) string {
	line, _, _ := strings.Cut(body, "\n")
	if !strings.HasPrefix(line, "# ") && !strings.HasPrefix(line, "#\t") {
		return ""
	}
	doc := parser.New(parser.GFM)
	doc.Set(line)
	if doc.Len() < 2 || doc.Block(1).Kind != parser.Heading || doc.Block(1).Level != 1 {
		return ""
	}
	return strings.Join(strings.Fields(plainInlineText(doc.Inlines(1))), " ")
}

func plainInlineText(inlines []parser.Inline) string {
	var out strings.Builder
	for _, v := range inlines {
		switch v.Kind {
		case parser.Text, parser.Code, parser.Math, parser.Mention, parser.Reference:
			out.WriteString(v.Text)
		case parser.LineBreak, parser.SoftBreak:
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func isUntitled(base string) bool {
	// Earlier releases created untitled files with a Simplified Chinese name.
	const legacyUntitled = "\u672a\u547d\u540d\u7b14\u8bb0"
	name, suffix, numbered := strings.Cut(base, " ")
	if name != untitled && name != legacyUntitled {
		return false
	}
	if !numbered {
		return true
	}
	n, err := strconv.Atoi(suffix)
	return err == nil && n >= 2 && strconv.Itoa(n) == suffix
}

// Index the entire note for search, and only its opening for the library preview.
func (e *Entry) index(body string) {
	e.title = ""
	fromFirstLine := isUntitled(e.Title())
	e.text = strings.ToLower(body)
	e.size = int64(len(body))
	if len(body) > 2048 {
		end := 2048
		for end > 0 && !utf8.RuneStart(body[end]) {
			end--
		}
		body = body[:end]
	}
	doc := parser.New(parser.GFM)
	doc.Set(body)
	previewStart := 0
	if body == NewNoteBody {
		previewStart = len(body)
	}
	var parts []string
	for i := 1; i < doc.Len() && len(parts) < 4; i++ {
		b := doc.Block(i)
		var raw string
		switch b.Kind {
		case parser.Heading, parser.Paragraph, parser.TableCell:
			raw = plainInlineText(doc.Inlines(i))
		case parser.CodeBlock:
			raw = doc.Lines(i)
		default:
			continue
		}
		raw = strings.TrimSpace(raw)
		if fromFirstLine && e.title == "" && raw != "" {
			first, rest, _ := strings.Cut(raw, "\n")
			e.title = strings.Join(strings.Fields(first), " ")
			if i == 1 {
				previewStart = b.End
				if rest != "" {
					if newline := strings.IndexByte(body[b.Start:b.End], '\n'); newline >= 0 {
						previewStart = b.Start + newline + 1
					}
				}
			}
			raw = rest
		}
		line := strings.Join(strings.Fields(raw), " ")
		if !fromFirstLine && i == 1 && b.Kind == parser.Heading && line == e.Title() {
			previewStart = b.End
			continue
		}
		if line == "" {
			continue
		}
		parts = append(parts, line)
	}
	e.Preview = strings.Clone(strings.TrimSpace(body[previewStart:]))
	e.Excerpt = strings.Join(parts, "\n\n")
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
			e.index(string(data))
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
	e.index(text)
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
			if !strings.Contains(strings.ToLower(name), query) && !strings.Contains(e.text, query) && !strings.Contains(strings.ToLower(e.title), query) {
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
