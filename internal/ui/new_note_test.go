package ui

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
)

func TestNewNoteTitleAndRenameOnEnter(t *testing.T) {
	a, tt := writingTest(t, "")
	a.newNote()
	tt.Frame()
	p := a.page
	old := a.current
	if body, err := a.files.Read(old); err != nil || body != store.NewNoteBody ||
		a.text != body || a.draft.State().Dirty || p.state.Selection().Head != 2 ||
		!p.showsTitlePlaceholder() || len(p.headings) != 0 || a.catalog[old].Title() != "Untitled" {
		t.Fatalf("new note: body=%q, draft=%+v, selection=%+v, err=%v", body, a.draft.State(), p.state.Selection(), err)
	}
	lines := p.state.LineStyles()
	marks := p.state.Replacements()
	if len(lines) != 1 || lines[0].Line != 0 || lines[0].Font.Size != 28 || lines[0].Font.Weight != 700 ||
		lines[0].LineHeight != float32(36)/28 || len(marks) != 1 || marks[0].Start != 0 || marks[0].End != 2 || marks[0].Text != "" {
		t.Fatalf("empty H1: styles=%+v, replacements=%+v", lines, marks)
	}
	if got := caretRect(t, &p.state, 2).H; got != 36 {
		t.Fatalf("empty H1 caret height=%v, want 36", got)
	}
	tt.Compose("he", 2)
	if p.showsTitlePlaceholder() || a.text != store.NewNoteBody {
		t.Fatal("composition should hide the placeholder without altering the draft")
	}
	tt.Type("河岸日志")
	if a.current != old || a.catalog[old].Title() != "河岸日志" || p.showsTitlePlaceholder() {
		t.Fatalf("live title: %q, path: %q", a.catalog[old].Title(), a.current)
	}
	tt.Key(commandKey(), ui.KeyS)
	if a.current != old {
		t.Fatal("Save renamed the note during title editing")
	}
	tt.Key(0, ui.KeyEnter)
	const named = "河岸日志.md"
	if a.page != p || a.current != named || a.Session().Current != named || !p.state.Focused() ||
		p.state.Buffer.Pos(p.state.Selection().Head).Line != 1 || a.titleCounts["河岸日志"] != 1 {
		t.Fatalf("rename lost state: path=%q, caret=%+v, focused=%v", a.current, p.state.Selection(), p.state.Focused())
	}
	if body, err := a.files.Read(named); err != nil || body != "# 河岸日志\n" {
		t.Fatalf("renamed body=%q, err=%v", body, err)
	}
	if _, err := a.files.Read(old); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old path: %v", err)
	}
	tt.Command("undo")
	if a.text != "# 河岸日志" || a.current != named {
		t.Fatalf("undo after rename: %q, %q", a.text, a.current)
	}
}

func TestNewNoteTitleOnLeavingAndBackspace(t *testing.T) {
	a, tt := writingTest(t, "")
	a.newNote()
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	if a.text != "" || a.page.state.Selection().Head != 0 {
		t.Fatalf("backspace: %q, caret=%+v", a.text, a.page.state.Selection())
	}
	a.newNote()
	tt.Frame()
	tt.Type("河岸日志")
	a.showHome()
	if a.current != "河岸日志.md" || !a.home {
		t.Fatalf("leaving title: %q, home=%v", a.current, a.home)
	}
	if err := a.open(a.current); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("更新")
	tt.Key(0, ui.KeyEnter)
	if err := a.FinishEditing(); err != nil || a.current != "河岸日志.md" {
		t.Fatalf("renamed an already-named note: path=%q, err=%v", a.current, err)
	}
}

func TestTapRestoredBlankTitle(t *testing.T) {
	a, tt := writingTest(t, store.NewNoteBody)
	a.layout.touch = true
	tt.SetSize(744, 1133)
	body, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("missing note editor")
	}
	caret := caretRect(t, &a.page.state, len(store.NewNoteBody))
	x, y := body.X+caret.X+36, body.Y+caret.Y+caret.H/2
	tt.FingerDown(x, y)
	tt.FingerUp(x, y)
	tt.Type("Paper")
	if a.text != "# Paper" {
		t.Fatalf("typing in the title placeholder produced %q", a.text)
	}
}
