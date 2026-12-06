package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func TestModifiedDeleteCancelsProseComposition(t *testing.T) {
	for _, tc := range []struct {
		name, mark string
		delete     func(*ui.Tester)
		next       string
	}{
		{"wrapped and leave", strings.Repeat("woxiangbaocun", 15), func(tt *ui.Tester) { tt.Key(ui.Cmd, ui.KeyBackspace) }, ""},
		{"candidate after cancellation", "woxiangbaocunzhengwen", func(tt *ui.Tester) { tt.Key(ui.Cmd, ui.KeyBackspace) }, "正文"},
		{"native delete word command", "zhongwen", func(tt *ui.Tester) { tt.Command("deleteWordLeft") }, ""},
		{"native delete line command", "zhongwen", func(tt *ui.Tester) { tt.Command("deleteToLineStart") }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const source, at = "KEEP:tail", len("KEEP:")
			a, tt := writingTest(t, source)
			tt.SetSize(440, 400)
			p := a.page
			p.state.Select(at, at)
			tt.Frame()
			tt.Compose(tc.mark, len(tc.mark))
			if len(tc.mark) > 100 && caretRect(t, &p.state, p.state.Cursor()).Y <= caretRect(t, &p.state, at).Y {
				t.Fatal("preedit did not wrap")
			}
			tc.delete(tt)
			if p.inputMethod.marked != nil || p.state.Buffer.String() != source || p.state.Selection() != (editor.Selection{Anchor: at, Head: at}) {
				t.Fatalf("cancel left %q, mark %v, selection %+v", p.state.Buffer.String(), p.inputMethod.marked, p.state.Selection())
			}
			if tc.next != "" {
				tt.Type(tc.next)
			}
			a.showHome()
			want := source
			if tc.next != "" {
				want = "KEEP:正文 tail"
			}
			if got, err := a.files.Read(a.current); err != nil || got != want {
				t.Fatalf("saved %q, want %q, error %v", got, want, err)
			}
		})
	}
	a, tt := writingTest(t, "KEEP:tail")
	a.page.state.Select(5, 5)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyBackspace)
	if a.text != "tail" {
		t.Fatalf("ordinary Cmd+Backspace saved %q", a.text)
	}
}

func TestOptionBackspaceRestoresAllProseSelections(t *testing.T) {
	const source = "KEEP:tail"
	a, tt := writingTest(t, source)
	p := a.page
	first := editor.Selection{Anchor: 4, Head: 0}
	last := editor.Selection{Anchor: 9, Head: 5}
	p.state.SetSelections(first, last)
	tt.Frame()
	tt.Compose("zhongwen", 8)
	// Tester routes Option+Backspace to the simulated input method.
	// Exercise the raw key that an input method can pass to Mu.
	if !p.state.OnInput(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace, Mods: ui.Alt}) {
		t.Fatal("editor did not take the modified delete")
	}
	tt.Frame()
	got := p.state.Selections()
	if p.inputMethod.marked != nil || p.state.Buffer.String() != source ||
		len(got) != 2 || got[0] != first || got[1] != last || p.state.Selection() != last {
		t.Fatalf("cancel left %q and selections %+v", p.state.Buffer.String(), got)
	}
}

func TestModifiedDeleteCancelsTableComposition(t *testing.T) {
	const source = "# T\n\n| Head |\n| --- |\n| AB |"
	a, tt := writingTest(t, source)
	if err := tt.Click("AB"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyRight)
	tt.Compose("zhongwen", 8)
	field := a.page.cell
	if !field.composing {
		t.Fatal("cell did not start composition")
	}
	tt.Key(ui.Cmd, ui.KeyBackspace)
	if field.composing || field.text != "AB" || a.text != source {
		t.Fatalf("cell = %q, composition = %v, note = %q", field.text, field.composing, a.text)
	}
	tt.Type("中文")
	if !strings.Contains(a.text, "| AB 中文 |") {
		t.Fatalf("typing after cancellation produced %q", a.text)
	}
}

func TestMarkedUnderlinePixelsAcrossWrappedRows(t *testing.T) {
	const prefix = "This is "
	a, tt := writingTest(t, prefix)
	tt.SetSize(440, 400)
	p := a.page
	p.state.Select(len(prefix), len(prefix))
	tt.Frame()
	mark := strings.Repeat("woxiangbaocun", 12)
	tt.Compose(mark, len(mark))
	before := tt.Image()
	body, _ := tt.Find("Note body")
	row := caretRect(t, &p.state, 0)
	layout, mapping := p.inputMethod.lineGeometry(0)
	lo, hi := 0, len(mapping)-1
	for mapping[lo] < len(prefix) {
		lo++
	}
	rects := layout.SelectionRects(ui.TextInputRange{Start: lo, End: hi})
	if len(rects) < 2 {
		t.Fatal("preedit did not span multiple visual rows")
	}
	tt.Type(mark)
	after := tt.Image()
	for i, rect := range rects {
		x := int(body.X + readingColumnLeft + rect.X)
		y := int(body.Y + row.Y + rect.Y + rect.H*.9)
		changed := 0
		for dx := 2; dx < int(rect.W)-2; dx++ {
			for dy := -1; dy <= 1; dy++ {
				if before.RGBAAt(x+dx, y+dy) != after.RGBAAt(x+dx, y+dy) {
					changed++
				}
			}
		}
		if changed < int(rect.W)/2 {
			t.Errorf("wrapped row %d changed only %d underline pixels", i, changed)
		}
	}
}

func TestNewTitlePlaceholderPixels(t *testing.T) {
	a, tt := writingTest(t, "")
	tt.Key(commandKey(), ui.KeyN)
	body, _ := tt.Find("Note body")
	caret := caretRect(t, &a.page.state, len(store.NewNoteBody))
	x, y := int(body.X+caret.X)+12, int(body.Y+caret.Y)
	countInk := func() int {
		im := tt.Image()
		ink := 0
		for dy := 0; dy < int(caret.H); dy++ {
			for dx := 0; dx < 55; dx++ {
				pixel := im.RGBAAt(x+dx, y+dy)
				if pixel.R < 240 || pixel.G < 240 || pixel.B < 240 {
					ink++
				}
			}
		}
		return ink
	}
	if got := countInk(); got < 20 {
		t.Fatalf("Title placeholder rendered only %d ink pixels", got)
	}
	tt.Compose("i", 1)
	if got := countInk(); got != 0 {
		t.Fatalf("composition left %d pixels in the placeholder area", got)
	}
	tt.Key(ui.Cmd, ui.KeyBackspace)
	if got := countInk(); got < 20 {
		t.Fatalf("cancel restored only %d placeholder pixels", got)
	}
	tt.Type("i")
	if got := countInk(); got != 0 {
		t.Fatalf("typing left %d pixels in the placeholder area", got)
	}
}

func TestUncommittedTitleStaysOutOfFilenameAndDraft(t *testing.T) {
	for _, leave := range []string{"home", "open", "new", "blur"} {
		t.Run(leave, func(t *testing.T) {
			a, tt := writingTest(t, "")
			tt.Key(commandKey(), ui.KeyN)
			old := a.current
			tt.Compose("wodetimu", 8)
			switch leave {
			case "home":
				a.showHome()
			case "open":
				if err := a.open("A.md"); err != nil {
					t.Fatal(err)
				}
			case "new":
				a.newNote()
			case "blur":
				// MyGo may release the client, calling UnmarkText before
				// the window's FinishEditing callback gets the focus event.
				a.page.inputMethod.UnmarkText()
				if err := a.FinishEditing(); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := a.files.Read(old); err != nil || got != store.NewNoteBody {
				t.Fatalf("%s saved as %q, error %v", old, got, err)
			}
			if _, err := a.files.Read("wodetimu.md"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("unexpected pinyin filename: %v", err)
			}
		})
	}
}

func TestCheckboxRelocatesAfterCompositionSpacing(t *testing.T) {
	const source = "# A\n\n第一句\n\n- [ ] task\n"
	a, tt := writingTest(t, source)
	at := strings.Index(source, "第一句") + len("第一句")
	a.page.state.Select(at, at)
	tt.Frame()
	tt.Compose("hao", 3)
	if err := tt.Click("Mark complete"); err != nil {
		t.Fatal(err)
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	const want = "# A\n\n第一句 hao\n\n- [x] task\n"
	if got, err := a.files.Read(a.current); err != nil || got != want {
		t.Fatalf("saved %q, want %q, error %v", got, want, err)
	}
}

func TestSlashTableWithPinyinComposition(t *testing.T) {
	a, tt := writingTest(t, "")
	tt.Type("/")
	tt.Compose("biaoge", 6)
	if !a.page.slash.open {
		t.Fatal("composition closed the slash menu")
	}
	tt.Type("表格")
	if !a.page.slash.open {
		t.Fatal("committed query closed the slash menu")
	}
	tt.Key(0, ui.KeyEnter)
	if a.page.cell == nil || strings.Contains(a.text, "/表格") || !strings.Contains(a.text, "| --- | --- |") {
		t.Fatalf("expected table in edit mode, got %q", a.text)
	}
}

func TestTableClickPlacesCaretAtGlyph(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		x          func(ui.Rect) float32
	}{
		{"left", "Xabcdef", func(box ui.Rect) float32 { return box.X + 4 }},
		{"middle", "abcXdef", func(box ui.Rect) float32 {
			lay := ui.ShapeText("abc", ui.Font{Family: theme.TableFont, Size: tableSize}, 0)
			w, _ := lay.Size()
			return box.X + 12 + w
		}},
		{"right", "abcdefX", func(box ui.Rect) float32 { return box.X + box.W - 8 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, "# Table\n\n| Head |\n| --- |\n| abcdef |")
			box, ok := tt.Find("abcdef")
			if !ok {
				t.Fatal("cell missing")
			}
			tt.ClickAt(tc.x(box), box.Y+box.H/2)
			tt.Type("X")
			if a.page.cell == nil || a.page.cell.text != tc.want {
				t.Fatalf("wanted %q, note is %q", tc.want, a.text)
			}
		})
	}
}

func TestInlineStylesFormatSelectionsIndependently(t *testing.T) {
	const source = "alpha\nbravo\ncharlie"
	for _, tc := range []struct {
		key         ui.Key
		mods        ui.Modifiers
		open, close string
	}{
		{ui.KeyB, 0, "**", "**"},
		{ui.KeyI, 0, "*", "*"},
		{ui.KeyU, 0, "<u>", "</u>"},
		{ui.KeyE, 0, "`", "`"},
		{ui.KeyS, ui.Shift, "~~", "~~"},
	} {
		t.Run(tc.open, func(t *testing.T) {
			a, tt := writingTest(t, source)
			tt.Key(ui.Cmd|ui.Alt, ui.KeyDown)
			for range 5 {
				tt.Key(ui.Shift, ui.KeyRight)
			}
			tt.Key(commandKey()|tc.mods, tc.key)
			want := tc.open + "alpha" + tc.close + "\n" + tc.open + "bravo" + tc.close + "\ncharlie"
			if a.text != want {
				t.Fatalf("formatted text = %q, want %q", a.text, want)
			}
			b := a.page.state.Buffer
			s := a.page.state.Selections()
			if len(s) != 2 || b.Slice(s[0].Start(), s[0].End()) != "alpha" || b.Slice(s[1].Start(), s[1].End()) != "bravo" {
				t.Fatalf("lost selections: %+v", s)
			}
			tt.Key(commandKey()|tc.mods, tc.key)
			if a.text != source {
				t.Fatalf("toggling both selections produced %q", a.text)
			}
			tt.Command("undo")
			if a.text != want {
				t.Fatalf("one undo restored %q", a.text)
			}
		})
	}
}

func TestOpeningOutlineRevealsActiveSection(t *testing.T) {
	var source strings.Builder
	source.WriteString("# Document\n\n")
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&source, "## Section %02d\n\nParagraph.\n\n", i)
	}
	a, tt := writingTest(t, source.String())
	tt.Key(ui.Cmd, ui.KeyEnd)
	tt.Key(commandKey()|ui.Shift, ui.KeyO)
	p := a.page
	active := p.activeHeading()
	if active < 90 {
		t.Fatalf("did not reach the final sections: %d", active)
	}
	title := p.headings[active].title
	if _, ok := tt.AccessByRole(ui.RoleButton, title); !ok {
		t.Fatalf("active section %q is outside the outline", title)
	}
	tt.Advance(250 * time.Millisecond)
	panel, _ := tt.Find("Outline headings")
	tt.Scroll(panel.X+50, panel.Y+50, 0, -1100)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, title); ok {
		t.Fatalf("manual scroll snapped back to %q", title)
	}
}
