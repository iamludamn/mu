package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func TestConflictRecovery(t *testing.T) {
	for _, action := range []string{"discard", "undo", "removed", "delete"} {
		t.Run(action, func(t *testing.T) {
			files, err := store.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer files.Close()
			for _, name := range []string{"A.md", "B.md"} {
				if err := files.Create(name, "original"); err != nil {
					t.Fatal(err)
				}
			}
			app, err := New(files, nil, store.Session{Current: "A.md"})
			if err != nil {
				t.Fatal(err)
			}
			p := filepath.Join(files.Dir(), "A.md")
			if action == "removed" {
				err = os.Remove(p)
			} else {
				err = os.WriteFile(p, []byte("external"), 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			app.page.state.Buffer.Edit(editor.Edit{Text: "my "})
			if err := app.Flush(); !errors.Is(err, store.ErrConflict) && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected a disk conflict, got %v", err)
			}
			switch action {
			case "undo":
				app.page.state.Buffer.Edit(editor.Edit{End: 3})
				app.edited()
			case "delete":
				app.form(deleteItem, app.current)
				app.submit()
			default:
				app.form(discardDraft, app.current)
				app.submit()
			}
			if app.state().Dirty || app.dialog.open {
				t.Fatal(app.state(), app.dialog.message)
			}
			if action == "discard" || action == "undo" {
				if app.current != "A.md" || app.text != "external" {
					t.Fatal(app.current, app.text)
				}
			} else if app.current != "B.md" {
				t.Fatal("missing fallback", app.current)
			}
			if err := app.open("B.md"); err != nil {
				t.Fatal(err)
			}
			if err := app.Flush(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRestoreSessionAndKeepLibraryFilter(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, dir := range []string{"field", "field/rain"} {
		if err := files.Mkdir(dir); err != nil {
			t.Fatal(err)
		}
	}
	const nested = "field/rain/audio.md"
	for _, p := range []string{nested, "A.md"} {
		if err := files.Create(p, ""); err != nil {
			t.Fatal(err)
		}
	}
	s := store.Session{Current: nested, SidebarOpen: true, Order: store.ByModified}
	app, err := New(files, nil, s)
	s.SidebarOpen = false
	if err != nil || !app.Session().Equal(s) {
		t.Fatal(app, err)
	}
	app.showHome()
	app.folder, app.query = "field", "audio"
	app.rebuildLibrary()
	if len(app.library) != 1 || app.library[0].Path != nested {
		t.Fatal(app.library)
	}
	if err := app.open(nested); err != nil || app.home {
		t.Fatal("note did not open", err)
	}
	app.showHome()
	if app.folder != "field" || app.query != "audio" || len(app.library) != 1 {
		t.Fatal("lost library context")
	}
	s.Current, s.Order = "../bad.md", 42
	app, err = New(files, nil, s)
	if err != nil || app.current != "A.md" || app.order != store.ByName || app.sidebarOpen {
		t.Fatal(app, err)
	}
	app.follow("missing.md", ui.Services{})
	if app.notice != "Linked note not found: missing.md" || app.current != "A.md" {
		t.Fatal(app.notice, app.current)
	}
}

// Exercise the editor, command overlay and file handoff through real MyGo input.
func TestCompositionAndNoteSwitch(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	for _, name := range []string{"Field.md", "Archive.md"} {
		if err := files.Create(name, ""); err != nil {
			t.Fatal(err)
		}
	}
	app, err := New(files, nil, store.Session{Current: "Archive.md"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Flush()
	tt := ui.NewTester(app.View, 1000, 640)
	if _, active := tt.TextCaret(); !active {
		t.Fatal("body did not accept typing on open")
	}
	tt.Compose("zhongwen", 8)
	if err := app.Flush(); err != nil || app.text != "" || app.draft.State().Dirty {
		t.Fatal("preedit reached the draft", app.text, err)
	}
	tt.Type("\u4e2d\u6587")
	if app.text != "\u4e2d\u6587" {
		t.Fatal("commit did not reach the draft", app.text)
	}
	tt.Command("undo")
	if app.text != "" {
		t.Fatalf("undo: %q", app.text)
	}
	tt.Command("redo")
	if app.text != "\u4e2d\u6587" {
		t.Fatalf("redo: %q", app.text)
	}
	old := app.current
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("fldm")
	tt.Key(0, ui.KeyEnter)
	if app.current != "Field.md" || app.text != "" {
		t.Fatalf("palette opened %q with %q", app.current, app.text)
	}
	got, err := files.Read(old)
	if err != nil || got != "\u4e2d\u6587" {
		t.Fatalf("switched before flushing %q: %q, %v", old, got, err)
	}
}

func TestFlushIncludesNativeCommitBeforeNextFrame(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if err := files.Create("temp.md", ""); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Current: "temp.md"})
	if err != nil {
		t.Fatal(err)
	}
	app.page.state.Buffer.Edit(editor.Edit{Text: "Final edit"})
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if text, err := files.Read("temp.md"); err != nil || text != "Final edit" {
		t.Fatal(text, err)
	}
}

func TestMarkdownTakesEffectAtTheCaret(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	if err := files.Create("A.md", ""); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Flush()
	tt := ui.NewTester(app.View, 1000, 640)
	st := &app.page.state
	hasMark := func(raw string) bool {
		for _, r := range st.Replacements() {
			if st.Buffer.Slice(r.Start, r.End) == raw {
				return true
			}
		}
		return false
	}
	tt.Type("# ")
	tt.Type("Under the bridge")
	if len(st.LineStyles()) != 1 || st.LineStyles()[0].Font.Size <= 20 || !hasMark("# ") {
		t.Fatal("heading did not render during typing", st.LineStyles(), st.Replacements())
	}
	tt.Type("\n\n**Ec")
	if hasMark("**") {
		t.Fatal("unclosed emphasis disappeared")
	}
	tt.Type("ho**")
	if !hasMark("**") || st.Cursor() != len(app.text) {
		t.Fatal("completed emphasis required a focus change", st.Replacements(), st.Cursor())
	}
	tt.Type(".")
	if app.text != "# Under the bridge\n\n**Echo**." {
		t.Fatal(app.text)
	}
	tt.Type("\n\n```sh\n# literal\n```\n\n[Other page](B.md)")
	for _, r := range st.Replacements() {
		if st.Buffer.Pos(r.Start).Line == 5 && st.Buffer.Slice(r.Start, r.End) == "# " {
			t.Fatal("code was rendered as a heading")
		}
	}
	tt.Type("\n")
	if err := files.Create("B.md", "Other page"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Other page"); err != nil {
		t.Fatal(err)
	}
	if app.current != "B.md" {
		t.Fatal("note link did not open", app.current)
	}
}

func TestWritingPreservesSurroundingMarkdownAndLineEndings(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const before = "---\r\nkey: value\r\n---\n\r\n```go\r\n// Keep\r\n```\n\n[ref]: https://example.org/\r\n\n| a | b |\r\n|:-|--:|\r\n| 1 | 2 |\r\n\n"
	if err := files.Create("A.md", before); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(app.View, 900, 600)
	tt.Key(commandKey(), ui.KeyEnd)
	tt.Type("Another line")
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	got, err := files.Read("A.md")
	if err != nil || got != before+"Another line" {
		t.Fatalf("raw file changed outside the edit: %q %v", got, err)
	}
}

func TestEditingAtRenderedBoundaries(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const raw = "# Title\n\nBody\n## Subheading\n"
	if err := files.Create("A.md", raw); err != nil {
		t.Fatal(err)
	}
	a, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Flush()
	tt := ui.NewTester(a.View, 1040, 640)
	tt.Type("New ")
	if a.text != "# New Title\n\nBody\n## Subheading\n" {
		t.Fatal("typing at title start", a.text)
	}
	st := &a.page.state
	at := st.Buffer.Offset(editor.Pos{Line: 3, Col: 3})
	st.Select(at, at)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	if !strings.Contains(a.text, "Body\nSubheading") {
		t.Fatal("backspace merged a heading into its previous paragraph", a.text)
	}
	tt.Key(commandKey(), ui.KeyEnd)
	tt.Type("[Bridge](B.md)")
	tt.Key(0, ui.KeyBackspace)
	if !strings.HasSuffix(a.text, "[Bridge](B.md") {
		t.Fatal("link deleted in one keypress", a.text)
	}
	tt.Type(")\nhttps://example.org/x")
	tt.Key(0, ui.KeyBackspace)
	if !strings.HasSuffix(a.text, "https://example.org/") {
		t.Fatal("URL boundary", a.text)
	}
	tt.Type("\n~\u597d~ ~~\u53d6\u6d88~~")
	for _, r := range st.Replacements() {
		if !utf8.ValidString(st.Buffer.Slice(r.Start, r.End)) {
			t.Fatal("invalid UTF-8 replacement", r)
		}
	}
}

func TestNativeMarkedTextStaysOutOfCommittedBuffer(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const raw = "🌱\u6cb3\u5cb8\r\nOriginal paragraph"
	if err := files.Create("A.md", raw); err != nil {
		t.Fatal(err)
	}
	a, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1000, 640)
	p := a.page
	in := p.inputMethod
	in.SetTextSelection(ui.TextInputRange{Start: 2, End: 4})
	in.SetMarkedText(nil, "he", ui.TextInputRange{Start: 2, End: 2})
	in.SetMarkedText(nil, "he'an", ui.TextInputRange{Start: 5, End: 5})
	tt.Frame()
	if r, ok := in.MarkedRange(); !ok || r.Start != 2 || r.End != 7 {
		t.Fatal(r, ok)
	}
	if virtual, _ := in.TextForRange(ui.TextInputRange{End: 7}); virtual != "🌱he'an" {
		t.Fatal(virtual)
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := files.Read("A.md"); got != raw || a.state().Dirty {
		t.Fatal("preedit saved", got)
	}
	in.SetMarkedText(nil, "", ui.TextInputRange{})
	if p.state.Buffer != in.stored || in.Selection().Range != (ui.TextInputRange{Start: 2, End: 4}) {
		t.Fatal("cancel lost original selection")
	}
	in.SetMarkedText(nil, "he", ui.TextInputRange{Start: 2, End: 2})
	in.ReplaceText(nil, "\u6cb3\u7554")
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := files.Read("A.md"); got != "🌱\u6cb3\u7554\r\nOriginal paragraph" {
		t.Fatal(got)
	}
	tt.Command("undo")
	if a.text != raw {
		t.Fatal("one undo must restore replaced selection", a.text)
	}
	in.SetTextSelection(ui.TextInputRange{Start: 4, End: 4})
	in.SetMarkedText(nil, "\u5cb8", ui.TextInputRange{Start: 1, End: 1})
	in.UnmarkText()
	tt.Command("undo")
	tt.Key(0, ui.KeyEnd)
	tt.Type("\u3002")
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := files.Read("A.md"); !strings.Contains(got, "\u3002") {
		t.Fatal("saving stayed blocked after unmark")
	}
}

func TestNestedMarkdownDecorations(t *testing.T) {
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	const raw = "First line\nSecond line\n======\n\n> | Image | Value |\n> | --- | --- |\n> | a | b |\n\n> ~~~go\n> # code\n> ~~~\n"
	if err := files.Create("A.md", raw); err != nil {
		t.Fatal(err)
	}
	a, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1040, 640)
	if _, ok := tt.Find("Value"); !ok {
		t.Fatal("nested table lost its cells")
	}
	st := &a.page.state
	var headingLines int
	for _, l := range st.LineStyles() {
		if l.Font.Family == theme.ProseFont && l.Font.Size == theme.HeadingSize[0] {
			headingLines++
		}
	}
	if headingLines != 2 {
		t.Fatal("setext lines", headingLines)
	}
	hidden := map[string]bool{}
	for _, r := range st.Replacements() {
		if r.Text == "" && r.Content == nil {
			hidden[st.Buffer.Slice(r.Start, r.End)] = true
		}
	}
	if !hidden["======\n"] || !hidden["> ~~~go"] || !hidden["> ~~~"] {
		t.Fatal(hidden)
	}
}

func TestNativeRepositionDuringMark(t *testing.T) {
	p := newPage("AB")
	in := p.inputMethod
	p.state.Select(1, 1)
	in.SetMarkedText(nil, "\u4e2d", ui.TextInputRange{Start: 1, End: 1})
	in.SetTextSelection(ui.TextInputRange{Start: 3, End: 3})
	in.ReplaceText(nil, "\u3002")
	if s := in.stored.String(); s != "A 中 B。" {
		t.Fatalf("moving the native caret redirected a later edit to the stale composition: %q", s)
	}
}
