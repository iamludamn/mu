package ui

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/cloud"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

type App struct {
	cloud cloudSync
	collaborationView

	files                   *store.Store
	rootName                string
	wake                    func()
	catalog                 store.Catalog
	order                   store.Order
	query, folder           string
	library                 []store.Entry
	grid                    libraryGrid
	folders                 []string
	titleCounts             map[string]int
	cardsScroll, rowsScroll ui.ListState
	current, text           string
	page                    *page
	version                 uint64
	draft                   *store.Draft
	lastWrite               time.Time
	home, list, sidebarOpen bool
	keySound                string
	sound                   keySoundEngine
	zoomStep                int
	pinchScale              float32
	picker                  bool
	recent                  []store.Entry
	layout                  viewport
	readingFocus            ui.Handle
	focusEditor             bool
	dialog                  dialog
	notice                  string
}

func New(files *store.Store, wake func(), saved store.Session) (*App, error) {
	if err := theme.PrepareFonts(); err != nil {
		return nil, err
	}
	a := &App{
		cloud: cloudSync{url: saved.CloudURL, migration: cloud.Migration{From: saved.CloudPreviousURL, Workspace: saved.CloudWorkspace}},
		files: files, rootName: filepath.Base(files.Dir()), wake: wake,
		keySound: keySoundNamed(saved.KeySound), list: saved.List, zoomStep: clampZoomStep(saved.ZoomStep),
		layout: viewport{touch: runtime.GOOS == "ios"},
	}
	if saved.Order == store.ByModified || saved.Current == "" && !saved.Home {
		a.order = store.ByModified
	}
	if err := a.scan(); err != nil {
		return nil, err
	}
	if saved.Current != "" {
		if e, ok := a.catalog[saved.Current]; !ok || e.Dir || a.open(saved.Current) != nil {
			a.chooseFirst()
		}
	}
	a.home = saved.Home || a.current == ""
	if a.home {
		a.focusEditor = false
	}
	if a.keySound != keySoundOff {
		queueKeySound(keySoundRequest{name: a.keySound})
	}
	return a, nil
}

func (a *App) Session() store.Session {
	s := store.Session{CloudURL: a.cloud.url, CloudPreviousURL: a.cloud.migration.From, CloudWorkspace: a.cloud.migration.Workspace, Current: a.current, Order: a.order, Home: a.home, List: a.list, ZoomStep: a.zoomStep}
	if a.keySound != keySoundOff {
		s.KeySound = a.keySound
	}
	return s
}

func (a *App) scan() error {
	catalog, err := a.files.Scan(a.catalog)
	if err != nil {
		return err
	}
	a.catalog = catalog
	a.folders = nil
	a.titleCounts = make(map[string]int)
	for _, e := range catalog.Search("", store.ByName) {
		if e.Dir {
			a.folders = append(a.folders, e.Path)
		} else {
			a.titleCounts[e.Title()]++
		}
	}
	if !a.catalog[a.folder].Dir {
		a.folder = ""
	}
	a.rebuildLibrary()
	if a.picker {
		a.recent = a.notes("", "", store.ByModified)
	}
	return nil
}

func (a *App) notes(query, folder string, order store.Order) []store.Entry {
	result := a.catalog.Search(query, order)
	files := result[:0]
	for _, e := range result {
		if !e.Dir && (folder == "" || within(e.Path, folder)) {
			files = append(files, e)
		}
	}
	return files
}

func (a *App) rebuildLibrary() {
	a.library = a.notes(a.query, a.folder, a.order)
	a.grid.columns = 0
}

// FinishEditing settles composition, saves the draft and finalizes its filename.
func (a *App) FinishEditing() error {
	if err := a.flushEditing(); err != nil {
		return err
	}
	return a.nameUntitled()
}

func (a *App) flushEditing() error {
	if a.page != nil {
		a.page.inputMethod.UnmarkText()
	}
	return a.Flush()
}

func (a *App) showHome() {
	if err := a.FinishEditing(); err != nil {
		a.report(err)
		return
	}
	a.closePicture()
	a.clearCollaboration()
	a.home, a.picker, a.focusEditor = true, false, false
	a.rebuildLibrary()
	if a.order == store.ByModified && len(a.library) > 0 && a.library[0].Path == a.current {
		a.libraryTop()
	}
}

func (a *App) newNote() {
	if err := a.FinishEditing(); err != nil {
		a.report(err)
		return
	}
	entry, err := a.files.CreateUntitled(a.parentDir())
	if err != nil {
		a.report(err)
		return
	}
	a.catalog[entry.Path] = entry
	a.titleCounts[entry.Title()]++
	a.bind(entry.Path, store.NewNoteBody)
	a.home, a.picker, a.focusEditor = false, false, true
	a.notice, a.query = "", ""
	if a.folder != "" && !within(entry.Path, a.folder) {
		a.folder = ""
	}
	a.refilterLibrary()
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
	if name != a.current || a.home {
		previous := a.current
		if err := a.FinishEditing(); err != nil {
			return err
		}
		if name == previous {
			name = a.current
		}
		body, err := a.files.Read(name)
		if err != nil {
			return err
		}
		if a.detectExternalChange(name, body) {
			a.scheduleExternalSync()
		}
		if name != a.current || body != a.text {
			a.bind(name, body)
		}
	}
	if a.home && !a.layout.touch {
		a.focusEditor = true
	}
	a.closePicture()
	a.home, a.picker = false, false
	return nil
}

func (a *App) bind(name, body string) {
	a.closePicture()
	if name != a.current {
		a.clearCollaboration()
		a.streamScroll = ui.ScrollState{}
	} else {
		a.comment = selectionComment{}
	}

	a.current, a.text = name, body
	a.draft, a.page = nil, nil
	a.lastWrite = time.Time{}
	a.focusEditor = name != "" && !a.layout.touch
	if name != "" {
		a.draft = a.files.Draft(name, body, a.wake)
		a.page = newPage(body)
		p := a.page
		p.inputMethod.discardOnUnmark = func(start int) bool {
			return store.IsUntitled(a.current) && p.state.Buffer.Snapshot().LineOf(start) == 0
		}
		a.page.onPicture = a.openPicture
		a.page.imageFile = func(rel string) ([]byte, error) { return a.files.ReadImage(path.Join(path.Dir(name), rel)) }
		a.version = a.page.state.Buffer.Version()
	}
	a.trackDraft()
}

func (a *App) edited() {
	if a.page == nil {
		return
	}
	buffer := a.page.inputMethod.stored
	if buffer.Version() == a.version {
		return
	}
	var body strings.Builder
	snapshot := buffer.Snapshot()
	_, _ = snapshot.WriteTo(&body)
	a.text, a.version = body.String(), snapshot.Version()
	if a.draft.Edit(a.text) {
		a.report(a.reloadDraft())
		return
	}
	a.indexCurrent()
	if a.home || a.picker || store.IsUntitled(a.current) {
		a.rebuildNoteLists()
	}
}

func (a *App) rebuildNoteLists() {
	a.rebuildLibrary()
	if a.picker {
		a.recent = a.notes("", "", store.ByModified)
	}
}

func (a *App) nameUntitled() error {
	old := a.current
	if !store.IsUntitled(old) {
		return nil
	}
	title := store.FirstHeadingTitle(a.text)
	if title == "" {
		return nil
	}
	if err := a.Flush(); err != nil {
		return err
	}
	name, err := a.files.RenameUntitled(old, title)
	if err != nil || name == old {
		return err
	}

	entry := a.catalog[old]
	delete(a.catalog, old)
	a.countTitle(entry.Title(), -1)
	entry.Path = name
	a.catalog[name] = entry
	a.catalog.Update(name, a.text, entry.Modified)
	a.countTitle(a.catalog[name].Title(), 1)
	a.current = name
	a.draft = a.files.Draft(name, a.text, a.wake)
	a.trackDraft()
	if a.cloud.timelines != nil {
		a.report(a.cloud.timelines.QueueRename(old, name))
	}
	a.lastWrite = time.Time{}
	a.rebuildNoteLists()
	return nil
}

func (a *App) indexCurrent() {
	e, ok := a.catalog[a.current]
	if !ok {
		return
	}
	a.catalog.Update(a.current, a.text, e.Modified)
	if title := a.catalog[a.current].Title(); title != e.Title() {
		a.countTitle(e.Title(), -1)
		a.countTitle(title, 1)
	}
}

func (a *App) countTitle(title string, change int) {
	a.titleCounts[title] += change
	if a.titleCounts[title] == 0 {
		delete(a.titleCounts, title)
	}
}

func (a *App) state() store.SaveState {
	if a.draft == nil {
		return store.SaveState{}
	}
	state := a.draft.State()
	if state.Modified.IsZero() || state.Modified.Equal(a.lastWrite) {
		return state
	}
	a.lastWrite = state.Modified
	e, ok := a.catalog[a.current]
	if ok && !state.Modified.Equal(e.Modified) {
		e.Modified = state.Modified
		a.catalog[a.current] = e
		if a.home {
			a.rebuildLibrary()
		}
		if a.picker {
			a.recent = a.notes("", "", store.ByModified)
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
		a.fallback()
	} else {
		a.indexCurrent()
		a.rebuildLibrary()
	}
	if a.detectExternalChanges() {
		a.scheduleExternalSync()
	}
	a.refreshEvents()
	return nil
}

func (a *App) Refresh() {
	if a.page != nil && len(a.page.assets) > 0 {
		a.page.assets = nil
		a.page.ready = false
	}
	a.edited()
	a.state()
	if err := a.scan(); err != nil {
		a.report(err)
		return
	}
	if a.detectExternalChanges() {
		a.scheduleExternalSync()
	}
	a.refreshEvents()
	if a.draft != nil && a.draft.State().Dirty {
		a.indexCurrent()
		a.rebuildLibrary()
		return
	}
	if _, ok := a.catalog[a.current]; !ok {
		a.bind("", "")
		a.fallback()
		return
	}
	body, err := a.files.Read(a.current)
	if err != nil {
		a.report(err)
	} else if body != a.text {
		a.bind(a.current, body)
		a.refreshEvents()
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

func (a *App) fallback() {
	if !a.home {
		a.chooseFirst()
	}
	if a.current == "" {
		a.home, a.picker = true, false
	}
}

func (a *App) parentDir() string {
	if a.home {
		if a.folder != "" {
			return a.folder
		}
		return "."
	}
	return path.Dir(a.current)
}
