package ui

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/iamludamn/mu/internal/store"
)

const (
	edit = iota
	split
	preview
)

var modes = [...]string{"编辑", "分屏", "预览"}
var modeKeys = [...]string{"edit", "split", "preview"}

type App struct {
	ThemeChanged func(dark bool)

	files    *store.Store
	rootName string
	wake     func()
	catalog  store.Catalog
	children map[string][]store.Entry
	expanded map[string]*bool
	filtered map[string]*bool
	order    store.Order
	query    string

	selected, current string
	text              string
	buffer            *ui.TextBuffer
	snapshot          ui.TextSnapshot
	draft             *store.Draft
	words             int
	mode              int
	sidebar, dark     bool
	drawer            bool
	layout            viewport
	focusEditor       bool
	startEditor       bool
	md                markdown.Options
	dialog            dialog
	notice            string
}

func New(files *store.Store, wake func(), saved store.Session) (*App, error) {
	a := &App{
		files: files, rootName: filepath.Base(files.Dir()), wake: wake,
		expanded: make(map[string]*bool), filtered: make(map[string]*bool),
		sidebar: true, mode: preview, dark: saved.Dark, layout: viewport{touch: runtime.GOOS == "ios"},
	}
	if mode := slices.Index(modeKeys[:], saved.Mode); mode >= 0 {
		a.mode = mode
	}
	if saved.Order == store.ByModified {
		a.order = saved.Order
	}
	a.md.OnTask = a.checkTask
	if err := a.scan(); err != nil {
		return nil, err
	}
	if e, ok := a.catalog[saved.Current]; !ok || e.Dir || a.open(saved.Current) != nil {
		a.chooseFirst()
	}
	return a, nil
}

func (a *App) Session() store.Session {
	return store.Session{Current: a.current, Mode: modeKeys[a.mode], Order: a.order, Dark: a.dark}
}

func (a *App) scan() error {
	catalog, err := a.files.Scan(a.catalog)
	if err != nil {
		return err
	}
	a.catalog = catalog
	a.buildTree()
	return nil
}

func (a *App) buildTree() {
	a.children = make(map[string][]store.Entry)
	for _, e := range a.catalog.Search(a.query, a.order) {
		dir := path.Dir(e.Path)
		a.children[dir] = append(a.children[dir], e)
	}
}

func (a *App) chooseFirst() {
	var first string
	for _, e := range a.catalog.Search("", a.order) {
		if !e.Dir && (first == "" || path.Dir(e.Path) == ".") {
			first = e.Path
			if path.Dir(first) == "." {
				break
			}
		}
	}
	if first != "" {
		a.report(a.open(first))
	}
}

func (a *App) open(name string) error {
	if name != a.current {
		if err := a.Flush(); err != nil {
			return err
		}
		body, err := a.files.Read(name)
		if err != nil {
			return err
		}
		a.bind(name, body)
	}
	a.selected = name
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		a.expanded[parent] = new(true)
		if a.query != "" {
			a.filtered[parent] = new(true)
		}
	}
	a.drawer = false
	return nil
}

func (a *App) bind(name, body string) {
	a.current, a.selected, a.text = name, name, body
	a.words, a.startEditor = wordCount(body), true
	a.md.Anchor = ""
	a.draft, a.buffer = nil, nil
	a.snapshot = ui.TextSnapshot{}
	if name != "" {
		a.draft = a.files.Draft(name, body, a.wake)
		a.buffer = ui.NewTextBuffer(body)
		a.snapshot = a.buffer.Snapshot()
	}
}

func (a *App) edited() {
	if a.buffer == nil {
		return
	}
	snapshot := a.buffer.Snapshot()
	if snapshot == a.snapshot {
		return
	}
	a.text, a.snapshot = snapshot.String(), snapshot
	a.words = wordCount(a.text)
	if a.draft.Edit(a.text) {
		a.report(a.reloadDraft())
		return
	}
	a.catalog.Update(a.current, a.text, a.catalog[a.current].Modified)
	if a.query != "" {
		a.buildTree()
	}
}

func (a *App) state() store.SaveState {
	if a.draft == nil {
		return store.SaveState{}
	}
	state := a.draft.State()
	e, ok := a.catalog[a.current]
	if ok && !state.Modified.IsZero() && !state.Modified.Equal(e.Modified) {
		e.Modified = state.Modified
		a.catalog[a.current] = e
		if a.order == store.ByModified {
			a.buildTree()
		}
	}
	return state
}

func (a *App) Flush() error {
	a.edited()
	if a.draft == nil {
		return nil
	}
	err := a.draft.Flush()
	a.state()
	return err
}

func (a *App) reloadDraft() error {
	body, err := a.draft.Reload()
	switch {
	case err == nil:
		a.bind(a.current, body)
	case errors.Is(err, fs.ErrNotExist):
		a.bind("", "")
	default:
		return err
	}
	a.notice = ""
	if err := a.scan(); err != nil {
		return err
	}
	if a.current == "" {
		a.chooseFirst()
	} else {
		a.catalog.Update(a.current, body, a.catalog[a.current].Modified)
		a.buildTree()
	}
	return nil
}

func (a *App) Refresh() {
	a.edited()
	if err := a.scan(); err != nil {
		a.report(err)
		return
	}
	if a.draft != nil && a.draft.State().Dirty {
		a.catalog.Update(a.current, a.text, a.catalog[a.current].Modified)
		a.buildTree()
		return
	}
	if _, ok := a.catalog[a.current]; !ok {
		a.bind("", "")
		a.chooseFirst()
		return
	}
	body, err := a.files.Read(a.current)
	if err != nil {
		a.report(err)
	} else if body != a.text {
		a.bind(a.current, body)
	}
}

func (a *App) report(err error) {
	if err == nil {
		return
	}
	if a.draft != nil && errors.Is(err, a.draft.State().Err) {
		return // The editor already shows the save error and recovery actions.
	}
	a.notice = err.Error()
}

func (a *App) setMode(mode int) {
	a.mode = mode
	a.focusEditor = mode != preview && !a.layout.touch
}

func (a *App) parentDir() string {
	if e, ok := a.catalog[a.selected]; ok && e.Dir {
		return e.Path
	}
	return path.Dir(a.selected)
}

func (a *App) branch(name string) *bool {
	table := a.expanded
	searching := strings.TrimSpace(a.query) != ""
	if searching {
		table = a.filtered
	}
	if b := table[name]; b != nil {
		return b
	}
	open := searching || path.Dir(name) == "."
	table[name] = &open
	return &open
}

func wordCount(text string) int {
	count, inWord := 0, false
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			count++
			inWord = false
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if !inWord {
				count++
			}
			inWord = true
		case !unicode.IsMark(r):
			inWord = false
		}
	}
	return count
}
