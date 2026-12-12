package ui

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func writingTest(t *testing.T, body string) (*App, *ui.Tester) {
	t.Helper()
	app := writingApp(t, body)
	return app, ui.NewTesterWith(app.View, 920, 740, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}

func writingApp(t *testing.T, body string) *App {
	t.Helper()
	files, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	if err = files.Create("A.md", body); err != nil {
		t.Fatal(err)
	}
	app, err := New(files, nil, store.Session{Current: "A.md"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Flush() })
	return app
}

func TestOpenNoteReflowsOnDesktopResize(t *testing.T) {
	source := "# 渡口\n\n" + strings.Repeat("早晨沿河走了一段路，雨水顺着木椅的纹路流下。", 10) + "\n下一段"
	app, tt := writingTest(t, source)
	measure := func(width int) (float32, float64) {
		t.Helper()
		tt.SetSize(width, 800)
		body, ok := tt.Find("Note body")
		if !ok || math.Abs(float64(2*body.X+body.W-float32(width))) > 1 {
			t.Fatalf("window %d: body %+v", width, body)
		}
		if _, ok := tt.Find("Outline sidebar"); ok {
			t.Fatalf("window %d: outline should start collapsed", width)
		}
		return body.W, app.page.state.LineTop(3) - app.page.state.LineTop(2)
	}
	narrow, tall := measure(720)
	wide, short := measure(1200)
	again, height := measure(720)
	if wide <= narrow || short >= tall || again != narrow || height != tall {
		t.Fatalf("column width / paragraph height: %.1f/%.1f → %.1f/%.1f → %.1f/%.1f", narrow, tall, wide, short, again, height)
	}
}

func TestDocumentTypesetting(t *testing.T) {
	raw := "# One\n\n## Two\n\n### Three\n\n#### Four\n\n##### Five\n\n###### Six\n\n~~Riverbank~~ <u>Old dock</u> and `hello`\n\n> Quote\n> Second line\n\n---\n\n```go\nfunc main() {}\n```\n"
	app, tt := writingTest(t, raw)
	p := app.page
	tt.Key(commandKey(), ui.KeyEnd)
	for i, want := range theme.HeadingSize {
		found := false
		for _, s := range p.state.LineStyles() {
			if s.Line == 2*i && s.Font.Size == want && s.Font.Weight == 700 && s.Font.Family == theme.ProseFont && s.LineHeight == theme.HeadingHeight[i]/want {
				found = true
			}
		}
		if !found {
			t.Fatal("heading", i, p.state.LineStyles())
		}
	}
	if len(p.decoration.marks) != 2 || !p.decoration.marks[1].under || len(p.decoration.boxes) != 1 || len(p.decoration.quotes) != 1 || len(p.inputMethod.gutters) != 1 {
		t.Fatal("missing document decorations", p.decoration, p.inputMethod.gutters)
	}
	labels := map[string]bool{}
	for _, r := range p.state.Replacements() {
		labels[r.Label] = true
	}
	if !labels["Horizontal rule"] || !labels["hello"] {
		t.Fatal("missing divider or code span", labels)
	}
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := app.files.Read("A.md"); got != raw {
		t.Fatal("styles changed Markdown", got)
	}
}

func TestQuoteStyleAndShiftReturn(t *testing.T) {
	a, tt := writingTest(t, "> First line\n\n`Inline code`")
	p := a.page
	p.state.Select(len("> First line"), len("> First line"))
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("Fourth line")
	want := "> First line\n> 第二行\n> \n> Fourth line\n\n`Inline code`"
	if a.text != want {
		t.Fatalf("Shift+Return produced %q, want %q", a.text, want)
	}
	if quotes := p.decoration.quotes; len(quotes) != 1 || quotes[0] != (blockRule{first: 0, last: 3}) {
		t.Fatalf("quote background does not span every line: %v", quotes)
	}
	for line := range 4 {
		if !slices.ContainsFunc(p.state.LineStyles(), func(style editor.LineStyle) bool {
			return style.Line == line && style.Font.Family == theme.Mono && style.Font.Size == theme.CodeSize
		}) {
			t.Fatalf("line %d is missing the quote font", line)
		}
	}
	if !slices.ContainsFunc(p.state.Replacements(), func(r editor.Replacement) bool {
		return r.Label == "Inline code" && r.Content != nil
	}) {
		t.Fatal("inline code is missing its render element")
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, err := a.files.Read("A.md"); err != nil || got != want {
		t.Fatalf("saved Markdown is %q, error %v", got, err)
	}
}

func TestQuoteBackgroundFillsTheWritingColumn(t *testing.T) {
	const note = "> 岸边\n\n河水\n> 靠近河面可以听见水声\n> 鸟群刚醒"
	a, tt := writingTest(t, note)
	caret := strings.Index(note, "河水")
	a.page.state.Select(caret, caret)
	for _, width := range []int{920, 440} {
		tt.SetSize(width, 740)
		tt.Frame()
		body, ok := tt.Find("Note body")
		if !ok {
			t.Fatal("missing editor")
		}
		pixels := tt.Image()
		// On the plain Classic canvas, this strip contains only the fill.
		// Find each visible block from its pixels, independently of LineTop.
		left := int(body.X) + readingColumnLeft
		right := left + int(readingColumnWidth(body.W))
		x := right - 10
		base := pixels.RGBAAt(right+2, int(body.Y)+2)
		var blocks []image.Rectangle
		inBlock := false
		for y := int(body.Y); y < int(body.Y+body.H); y++ {
			shaded := pixels.RGBAAt(x, y) != base
			if shaded && !inBlock {
				blocks = append(blocks, image.Rect(left, y, right, y))
			}
			if shaded {
				blocks[len(blocks)-1].Max.Y = y + 1
			}
			inBlock = shaded
		}
		if len(blocks) != 2 {
			t.Fatalf("at width %d, expected two visible quote fills, got %v", width, blocks)
		}
		inkTint := a.page.decoration.quoteColor
		if inkTint.A != ui.RGB(0, 0, 0).Alpha(.05).A {
			t.Errorf("quote tint alpha = %d, want 5%%", inkTint.A)
		}
		for _, block := range blocks {
			ink := darkInk(pixels, block)
			if ink.Empty() {
				t.Fatalf("no quote text inside %v", block)
			}
			// Allow for font ascent, descent and antialiasing when measuring
			// the 12-point inset against the actual CJK glyphs.
			top, bottom := ink.Min.Y-block.Min.Y, block.Max.Y-ink.Max.Y
			if top < 10 || top > 18 || bottom < 10 || bottom > 18 {
				t.Errorf("quote %v at width %d: top/bottom space %d/%d", block, width, top, bottom)
			}
			y := (block.Min.Y + block.Max.Y) / 2
			fill := pixels.RGBAAt(x, y)
			for _, edge := range []int{block.Min.Y, block.Max.Y - 1} {
				if pixels.RGBAAt(left, edge) != pixels.RGBAAt(x, edge) || pixels.RGBAAt(right-1, edge) != pixels.RGBAAt(x, edge) {
					t.Errorf("at width %d, quote %v has rounded corners at y=%d", width, block, edge)
				}
			}
			if pixels.RGBAAt(left+1, y) != fill || pixels.RGBAAt(right-2, y) != fill || pixels.RGBAAt(left-2, y) != base || pixels.RGBAAt(right+2, y) != base {
				t.Errorf("at width %d, quote %v does not fill exactly the writing column", width, block)
			}
		}
		between := image.Rect(left, blocks[0].Max.Y, right, blocks[1].Min.Y)
		if darkInk(pixels, between).Empty() {
			t.Fatal("expected plain paragraph between the quote backgrounds", between)
		}
	}
}

func TestQuoteShiftReturnUsesMarkdownContext(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"> > Nested", "> > Nested\n> > "},
		{"- > Quoted list item", "- > Quoted list item\n  > "},
		{"> - > Nested list quote", "> - > Nested list quote\n>   > "},
		{"> First line\nLazy continuation", "> First line\nLazy continuation\n> "},
		{"> ```\n> > in code", "> ```\n> > in code\n> "},
		{"```\n> In code", "```\n> In code\n"},
		{"- List", "- List\n  "},
	} {
		t.Run(tc.before, func(t *testing.T) {
			a, tt := writingTest(t, tc.before)
			a.page.state.Select(len(tc.before), len(tc.before))
			tt.Key(ui.Shift, ui.KeyEnter)
			if a.text != tc.after {
				t.Fatalf("got %q, want %q", a.text, tc.after)
			}
		})
	}
}

func TestDocumentListEditing(t *testing.T) {
	for _, tc := range []struct{ name, src, after string }{
		{"bullet", "- Under the bridge", "- Under the bridge\n- "}, {"number", "8. Record", "8. Record\n9. "}, {"checked", "- [x] Done", "- [x] Done\n- [ ] "}, {"quote", "> Record", "> Record\n> "}, {"nested", "> - Field", "> - Field\n> - "}, {"exit", "- [ ] ", ""}, {"fence", "```\n- As written", "```\n- As written\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, tc.src)
			tt.Key(commandKey(), ui.KeyEnd)
			tt.Key(0, ui.KeyEnter)
			if a.text != tc.after {
				t.Fatalf("Return produced %q, want %q", a.text, tc.after)
			}
		})
	}
	a, tt := writingTest(t, "")
	tt.Type("[]")
	tt.Type(" ")
	tt.Type("Listen")
	if a.text != "- [ ] Listen" {
		t.Fatal(a.text)
	}
	a.page.inputMethod.ReplaceText(nil, "\n")
	tt.Frame()
	if a.text != "- [ ] Listen\n- [ ] " {
		t.Fatal("native continuation", a.text)
	}
	a.page.inputMethod.ReplaceText(nil, "\n")
	tt.Frame()
	if a.text != "- [ ] Listen\n\n" {
		t.Fatal("native exit", a.text)
	}
}

func TestListContinuationAlignsWithFirstCharacter(t *testing.T) {
	for _, body := range []string{
		"- 河岸", "- [x] 河岸", "123. 河岸", "- 上游\n  - 河岸", "> - 河岸",
	} {
		t.Run(body, func(t *testing.T) {
			a, tt := writingTest(t, body)
			p := a.page
			p.state.Select(len(body), len(body))
			first := p.state.Buffer.Pos(len(body)).Line
			xAt := func(line, at int) float32 {
				layout, offsets := p.inputMethod.lineGeometry(line)
				return layout.Caret(sort.SearchInts(offsets, at)).X
			}
			tt.Key(ui.Shift, ui.KeyEnter)
			x := xAt(first, len(body)-len("河岸"))
			for _, suffix := range []string{"", "细雨"} {
				tt.Type(suffix)
				start := p.state.Buffer.Len() - len(suffix)
				if got := xAt(first+1, start); math.Abs(float64(x-got)) > 1 {
					t.Errorf("text starts at %.1f, continuation at %.1f with %q", x, got, suffix)
				}
			}
		})
	}
}

func TestListNumberingAndEmptyChildWhileEditing(t *testing.T) {
	const body = "8. 计划\n9. 勘景\n10. 记录"
	a, tt := writingTest(t, body)
	p := a.page
	at := strings.Index(body, "\n10.")
	p.state.Select(at, at)
	tt.Key(0, ui.KeyTab)
	var labels []string
	for _, r := range p.state.Replacements() {
		if r.Label != "" {
			labels = append(labels, r.Label)
		}
	}
	if !slices.Equal(labels, []string{"8.", "1.", "9."}) {
		t.Fatalf("display numbers after nesting = %v", labels)
	}
	a, tt = writingTest(t, "- 计划")
	p = a.page
	p.state.Select(len("- 计划"), len("- 计划"))
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyTab)
	if a.text != "- 计划\n  - " {
		t.Fatal(a.text)
	}
	for _, style := range p.state.LineStyles() {
		if style.Line == 0 && style.Font.Size == theme.HeadingSize[1] {
			t.Fatal("the empty child turned its parent into a heading while typing")
		}
	}
}

func TestParagraphAfterListOrQuote(t *testing.T) {
	for _, tc := range []struct {
		begin, prefix string
		parent        parser.Kind
	}{
		{"- [x] Listen", "", parser.Root},
		{"1. Listen", "", parser.Root},
		{"> Listen", "", parser.Root},
		{"> - Listen", "> ", parser.Quote},
		{"> > Listen", "> ", parser.Quote},
	} {
		t.Run(tc.begin, func(t *testing.T) {
			a, tt := writingTest(t, tc.begin)
			a.page.state.Select(len(tc.begin), len(tc.begin))
			tt.Key(0, ui.KeyEnter)
			tt.Key(0, ui.KeyEnter)
			tt.Type("Back at the river.")
			want := tc.begin + "\n" + strings.TrimSpace(tc.prefix) + "\n" + tc.prefix + "Back at the river."
			if a.text != want {
				t.Fatalf("got %q, want %q", a.text, want)
			}
			d := a.page.markdown
			paragraph := d.Block(d.Len() - 1)
			if paragraph.Kind != parser.Paragraph || d.Block(paragraph.Parent).Kind != tc.parent {
				t.Fatalf("new paragraph is inside %s", d.Block(paragraph.Parent).Kind)
			}
		})
	}
}

func TestEmptyTaskAndCodeGutter(t *testing.T) {
	body := "```go\n" + strings.Repeat("x\n", 10) + "```\n\n"
	a, tt := writingTest(t, body)
	p := a.page
	if one, ten := p.inputMethod.gutters[1], p.inputMethod.gutters[10]; len(one) != len(ten) || strings.TrimSpace(one) != "1" || strings.TrimSpace(ten) != "10" {
		t.Fatalf("line numbers %q and %q", one, ten)
	}
	p.state.Select(len(body), len(body))
	tt.Type("[]")
	tt.Type(" ")
	if _, ok := tt.Find("Mark complete"); !ok {
		t.Fatal("empty task has no checkbox")
	}
	tt.Type("Visit the river")
	tt.Key(0, ui.KeyEnter)
	count := 0
	for _, r := range p.state.Replacements() {
		if r.Label == "Mark complete" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("got %d checkboxes after continuing a task", count)
	}
}

func TestMarksFollowInlineFaces(t *testing.T) {
	const raw = "Here is **MMMMM WWWWW** and ~~tide~~.\n"
	a, tt := writingTest(t, raw)
	p := a.page
	p.state.Select(len(raw), len(raw))
	tt.Frame()
	layout, mapping := p.inputMethod.lineGeometry(0)
	x := layout.Caret(sort.SearchInts(mapping, strings.Index(raw, "tide"))).X
	spans := []ui.Span{{Text: "Here is "}, {Text: "MMMMM WWWWW", Weight: 700}, {Text: " and tide."}}
	expected := ui.ShapeRichText(spans, p.state.Font, p.inputMethod.wrapWidth).Caret(len("Here is MMMMM WWWWW and ")).X
	if math.Abs(float64(x-expected)) > 1 {
		t.Fatalf("strike starts at %g, formatted text starts at %g", x, expected)
	}
}

func TestCommandsAndCompositionOnRenderedContent(t *testing.T) {
	raw := "Opening\n## Subheading\n\n| A | B |\n| --- | --- |\n| One | Two |\n\n[end](#end)\n\n## end\n"
	a, tt := writingTest(t, raw)
	p := a.page
	at := strings.Index(raw, "Subheading")
	p.state.Select(at, at)
	tt.Frame()
	tt.Command("delete")
	if !strings.HasPrefix(a.text, "Opening\nSubheading") {
		t.Fatal("command joined lines", a.text)
	}
	p.state.Select(0, 0)
	p.inputMethod.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	tt.Frame()
	if err := tt.Click("B"); err != nil {
		t.Fatal(err)
	}
	if p.inputMethod.marked != nil {
		t.Fatal("table click left composition active")
	}
	tt.Type("C")
	tt.Frame()
	if !strings.Contains(a.text, "BC") || !strings.HasPrefix(a.text, "niOpening") {
		t.Fatal(a.text)
	}
	p.state.Select(0, 0)
	p.inputMethod.SetMarkedText(nil, "hao", ui.TextInputRange{Start: 3, End: 3})
	tt.Frame()
	a.follow("#end", ui.Services{})
	p.inputMethod.ReplaceText(nil, "the ")
	tt.Frame()
	if !strings.Contains(a.text, "## the end") || p.inputMethod.marked != nil {
		t.Fatal(a.text)
	}
}

func TestDesktopFileMenuSurvivesPointerMove(t *testing.T) {
	for _, width := range []int{744, 1200} {
		a, tt := writingTest(t, "A paragraph")
		a.showHome()
		tt.SetSize(width, 900)
		tt.Frame()
		card, ok := tt.Find("A.md")
		if !ok {
			t.Fatal("missing note")
		}
		tt.Move(card.X+8, card.Y+8)
		if err := tt.Click("A.md actions"); err != nil {
			t.Fatal(err)
		}
		r, ok := tt.Find("Rename")
		if !ok {
			t.Fatal("missing menu")
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		if !a.dialog.open || a.dialog.kind != renameItem {
			t.Fatal("menu vanished", width)
		}
	}
}

func TestDocumentInlineCommands(t *testing.T) {
	a, tt := writingTest(t, "Rain")
	p := a.page
	for _, tc := range []struct {
		key  ui.Key
		mods ui.Modifiers
		want string
	}{{ui.KeyB, commandKey(), "**Rain**"}, {ui.KeyI, commandKey(), "*Rain*"}, {ui.KeyE, commandKey(), "`Rain`"}, {ui.KeyU, commandKey(), "<u>Rain</u>"}, {ui.KeyS, commandKey() | ui.Shift, "~~Rain~~"}} {
		p.state.Select(0, len("Rain"))
		tt.Key(tc.mods, tc.key)
		if a.text != tc.want {
			t.Fatalf("got %q want %q", a.text, tc.want)
		}
		tt.Key(tc.mods, tc.key)
		if a.text != "Rain" {
			t.Fatal("toggle failed", a.text)
		}
	}
}

func TestStrikethroughKeepsCompleteRunes(t *testing.T) {
	a, tt := writingTest(t, "~\u597d~ and ~~\u53d6\u6d88~~\n")
	st := &a.page.state
	st.GoTo(editor.Pos{Line: 1})
	tt.Frame()
	if len(a.page.decoration.marks) != 2 {
		t.Fatal("missing strike")
	}
	for _, m := range a.page.decoration.marks {
		v := st.Buffer.Slice(m.start, m.end)
		if v != "\u597d" && v != "\u53d6\u6d88" {
			t.Fatal(v)
		}
	}
}

func TestLocalDocumentImageAndFootnote(t *testing.T) {
	raw := "# Image\n\n  ![Shoreline](Shoreline.svg)  \n\nInline ![**shore**](Shoreline.svg) here.\n\nSee the footnote[^1].\n\n[^1]: South of the bridge.\n"
	a, tt := writingTest(t, raw)
	err := os.WriteFile(filepath.Join(a.files.Dir(), "Shoreline.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><rect width="120" height="60" fill="#445566"/></svg>`), 0600)
	if err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	inline := strings.Index(raw, "![**shore**]")
	for _, r := range a.page.state.Replacements() {
		if r.Start >= inline && r.Start < inline+len("![**shore**](Shoreline.svg)") {
			t.Fatalf("inline image source was replaced: %+v", r)
		}
	}
	for _, width := range []int{920, 460} {
		tt.SetSize(width, 740)
		body, _ := tt.Find("Note body")
		im := tt.Image()
		var bounds image.Rectangle
		for y := int(body.Y); y < int(body.Y+body.H); y++ {
			for x := int(body.X); x < int(body.X+body.W); x++ {
				pixel := im.RGBAAt(x, y)
				if pixel.R == 0x44 && pixel.G == 0x55 && pixel.B == 0x66 {
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if bounds.Dx() != 120 || bounds.Dy() != 60 || math.Abs(float64(bounds.Min.X+bounds.Max.X)-float64(2*(body.X+readingColumnLeft)+readingColumnWidth(body.W))) > 2 {
			t.Fatalf("image %v not centered at its original size in %+v", bounds, body)
		}
	}
	if err := tt.Click("Footnote 1"); err != nil {
		t.Fatal(err)
	}
	if a.page.state.Cursor() != strings.Index(raw, "[^1]:") {
		t.Fatal("footnote led elsewhere", a.page.state.Cursor())
	}
	if a.text != raw {
		t.Fatal(a.text)
	}
}

func TestDocumentImagePreview(t *testing.T) {
	const raw = "# Image\n\n![Shoreline](Shoreline.svg)\n\nAfter"
	const label = "Shoreline"
	for _, tc := range []struct {
		name string
		act  func(*testing.T, *App, *ui.Tester)
	}{
		{"escape", func(_ *testing.T, _ *App, tt *ui.Tester) { tt.Key(0, ui.KeyEscape) }},
		{"space", func(_ *testing.T, _ *App, tt *ui.Tester) { tt.TypeKey(0, ui.KeySpace, " ") }},
		{"close button", func(t *testing.T, _ *App, tt *ui.Tester) {
			if err := tt.Click("Close image preview"); err != nil {
				t.Fatal(err)
			}
		}},
		{"backdrop", func(_ *testing.T, _ *App, tt *ui.Tester) { tt.ClickAt(24, 370) }},
		{"edit Markdown", func(t *testing.T, _ *App, tt *ui.Tester) {
			if err := tt.Click("Edit Markdown"); err != nil {
				t.Fatal(err)
			}
		}},
		{"switch note", func(t *testing.T, a *App, _ *ui.Tester) {
			if err := a.files.Create("B.md", "# Another note"); err != nil {
				t.Fatal(err)
			}
			if err := a.open("B.md"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, raw)
			if err := os.WriteFile(filepath.Join(a.files.Dir(), "Shoreline.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><rect width="120" height="60" fill="#445566"/></svg>`), 0600); err != nil {
				t.Fatal(err)
			}
			a.Refresh()
			tt.Frame()
			thumb, ok := tt.Find(label)
			if !ok || thumb.W != 120 || thumb.H != 60 {
				t.Fatalf("unexpected thumbnail bounds: %+v", thumb)
			}
			st := &a.page.state
			before := st.Selection()
			start, end := strings.Index(raw, "!["), strings.LastIndex(raw, ")")+1
			rendered := func() bool {
				return slices.ContainsFunc(st.Replacements(), func(r editor.Replacement) bool {
					return r.Start == start && r.End == end && r.Content != nil
				})
			}
			tt.ClickAt(thumb.X+thumb.W+20, thumb.Y+thumb.H/2)
			if a.dialog.open || rendered() {
				t.Fatal("clicking the margin should enter the source without opening a preview")
			}
			st.Select(before.Anchor, before.Head)
			tt.Frame()
			tt.ClickAt(thumb.X+thumb.W/2, thumb.Y+thumb.H/2)
			if !a.dialog.open || a.dialog.kind != imagePreview || st.Selection() != before || !rendered() {
				t.Fatalf("image click changed the editor or failed to open the preview: %+v", st.Selection())
			}

			tt.ClickAt(460, 370)
			if !a.dialog.open {
				t.Fatal("clicking the enlarged image dismissed the preview")
			}
			pixels := tt.Image()
			var bounds image.Rectangle
			for y := 300; y < 440; y++ {
				for x := 330; x < 590; x++ {
					if pixel := pixels.RGBAAt(x, y); pixel.R == 0x44 && pixel.G == 0x55 && pixel.B == 0x66 {
						bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if want := image.Rect(340, 310, 580, 430); bounds != want {
				t.Fatalf("enlarged image bounds = %v, want %v", bounds, want)
			}
			tc.act(t, a, tt)
			tt.Frame()
			if _, ok := tt.Find("Image preview"); a.dialog.open || ok {
				t.Fatal("image preview stayed visible")
			}
			switch tc.name {
			case "edit Markdown":
				if st.Cursor() != end || !st.Focused() || rendered() {
					t.Fatalf("source did not become editable at %d: cursor=%d, focused=%v", end, st.Cursor(), st.Focused())
				}
				tt.Type("!")
				if st.Buffer.String() != raw[:end]+"!"+raw[end:] {
					t.Fatal("typing did not edit the Markdown image line")
				}
			case "switch note":
				if a.current != "B.md" {
					t.Fatalf("current note = %q", a.current)
				}
			default:
				if st.Selection() != before || !rendered() || st.Buffer.String() != raw {
					t.Fatal("dismissal changed the selection, source, or thumbnail")
				}
				st.Select(start-1, start-1)
				tt.Frame()
				tt.Key(0, ui.KeyDown)
				if st.Cursor() < start || st.Cursor() > end || rendered() {
					t.Fatalf("Down arrow did not reveal Markdown at cursor %d", st.Cursor())
				}
			}
		})
	}
}

func TestSidebarFollowsNotesAndStartsClosedEachSession(t *testing.T) {
	a, tt := writingTest(t, "# Ferry")
	tt.Key(commandKey(), ui.KeyK)
	tt.Type(outlineToggleLabel)
	tt.Key(0, ui.KeyEnter)
	if a.dialog.open || !a.sidebarOpen {
		t.Fatal("palette did not open the sidebar")
	}
	if err := a.files.Create("B.md", "# Crossing"); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	if err := a.open("B.md"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("Crossing"); !ok {
		t.Fatal("sidebar did not follow the current note")
	}
	session, err := a.files.Prepare(t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Save(a.Session()); err != nil {
		t.Fatal(err)
	}
	saved, err := session.Load()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := New(a.files, nil, saved)
	if err != nil || reopened.sidebarOpen || reopened.current != "B.md" {
		t.Fatal("workspace did not restore its note with the sidebar closed", saved, err)
	}
	view := ui.NewTester(reopened.View, 900, 600)
	if _, ok := view.Find("Outline sidebar"); ok {
		t.Fatal("sidebar was visible on the first frame")
	}
}

func TestCopyCurrentNotePathForExternalEditing(t *testing.T) {
	a, tt := writingTest(t, "# Same title")
	const rel = "资料/访谈 #1.md"
	if err := os.Mkdir(filepath.Join(a.files.Dir(), "资料"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := a.files.Create(rel, "# Same title"); err != nil {
		t.Fatal(err)
	}
	if err := a.open(rel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.page.state.Select(len(a.text), len(a.text))
	tt.Type(" 新内容")
	if err := tt.Click("Copy file path"); err != nil {
		t.Fatal(err)
	}
	name := tt.Clipboard()
	if want := filepath.Join(a.files.Dir(), filepath.FromSlash(rel)); name != want {
		t.Fatalf("copied %q, want %q", name, want)
	}
	if b, err := os.ReadFile(name); err != nil || string(b) != "# Same title 新内容" {
		t.Fatalf("read using copied path: %q, %v", b, err)
	}
	if err := os.WriteFile(name, []byte("Agent edit"), 0600); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	if a.text != "Agent edit" {
		t.Fatal(a.text)
	}
}

func TestStyleKeyShowsTransientCue(t *testing.T) {
	_, tt := writingTest(t, "")
	tt.Key(commandKey(), ui.KeyB)
	if _, ok := tt.Find("Style status: Bold"); !ok {
		t.Fatal("Cmd+B did not show Bold cue")
	}
	tt.Type("重点")
	tt.Key(commandKey(), ui.KeyB)
	if _, ok := tt.Find("Style status: Bold off"); !ok {
		t.Fatal("second Cmd+B did not show Bold off cue")
	}
	tt.Key(commandKey(), ui.KeyI)
	if _, ok := tt.Find("Style status: Italic"); !ok {
		t.Fatal("Cmd+I did not show Italic cue")
	}
	tt.Key(commandKey(), ui.KeyE)
	if _, ok := tt.Find("Style status: Code"); !ok {
		t.Fatal("Cmd+E did not show Code cue")
	}
}

func TestProseStrongClickAndEdit(t *testing.T) {
	const raw = "正文 **构建频率 OS** 结尾\n下一行"
	app, tt := writingTest(t, raw)
	p := app.page
	p.state.Select(len(raw), len(raw))
	tt.Frame()
	start := strings.Index(raw, "构建")
	want := start + len("构建")
	before := p.state.LineTop(1)
	body, ok := tt.Find("Note body")
	r, positioned := p.state.Rect(start)
	if !ok || !positioned {
		t.Fatal("missing bold span geometry")
	}
	target := caretRect(t, &p.state, want)
	x, y := body.X+target.X, body.Y+target.Y+target.H/2
	tt.Press(body.X+8, y)
	tt.Move(x, y)
	tt.Release(x, y)
	if p.state.SelectedText() != "正文 **构建" {
		t.Fatalf("drag selection: %q", p.state.SelectedText())
	}
	p.state.Select(len(raw), len(raw))
	tt.Frame()
	tt.ClickAt(x, y)
	if p.state.Cursor() != want {
		t.Fatalf("clicked caret at %d, want %d", p.state.Cursor(), want)
	}
	if p.state.LineTop(1) != before {
		t.Fatalf("editing span changed row height: %v → %v", before, p.state.LineTop(1))
	}
	caret, ok := p.state.Rect(p.state.Cursor())
	if !ok || caret.Y != r.Y || caret.H != r.H {
		t.Fatalf("editing changed caret row: %+v → %+v", r, caret)
	}
	tt.Compose("xin", 3)
	if p.state.LineTop(1) != before {
		t.Fatal("composition shifted the next row")
	}
	tt.Type("新")
	if want := strings.Replace(raw, "构建", "构建新", 1); app.text != want {
		t.Fatalf("typed Markdown %q, want %q", app.text, want)
	}
}

func TestProseStrongSharesBodyBaseline(t *testing.T) {
	const raw = "H **H** H\nnext"
	app, tt := writingTest(t, raw)
	p := app.page
	p.state.Select(len(raw), len(raw))
	tt.Frame()
	body, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("missing note body")
	}
	im := tt.Image()
	var bottom int
	for _, at := range []int{0, strings.Index(raw, "**") + 2, strings.LastIndex(raw, "H")} {
		r, ok := p.state.Rect(at)
		if !ok {
			t.Fatalf("missing row geometry at byte %d", at)
		}
		x, y := int(body.X+r.X), int(body.Y+r.Y)
		ink := darkInk(im, image.Rect(x, y, x+int(r.H/2), y+int(r.H)))
		if ink.Empty() {
			t.Fatalf("no ink for H at byte %d", at)
		}
		if bottom != 0 && ink.Max.Y != bottom {
			t.Fatalf("H at byte %d ends at pixel %d, want %d", at, ink.Max.Y, bottom)
		}
		bottom = ink.Max.Y
	}
}

func TestListMarkerEditingKeepsTextAligned(t *testing.T) {
	for _, markers := range [][4]string{{"1. ", "2. ", "3. ", "4. "}, {"9. ", "10. ", "11. ", "12. "}, {"- ", "- ", "- ", "- "}, {"* ", "* ", "* ", "* "}, {"- [ ] ", "- [ ] ", "- [ ] ", "- [ ] "}} {
		t.Run(markers[0], func(t *testing.T) {
			raw := markers[0] + "Runner\n" + markers[1] + "MacOS\n" + strings.Repeat(" ", len(strings.TrimSuffix(markers[1], "[ ] "))) + "continuation\n" + markers[2] + "Binary\n" + markers[3] + "Plugin\n"
			a, tt := writingTest(t, raw)
			st := &a.page.state
			names := []string{"Runner", "MacOS", "continuation", "Binary", "Plugin"}
			positions := make([]int, len(names))
			for i, name := range names {
				positions[i] = strings.Index(raw, name)
			}
			st.Select(len(raw), len(raw))
			tt.Frame()
			want := caretRect(t, st, positions[0])
			for at := positions[1] - len(markers[1]); at <= positions[1]; at++ {
				st.Select(at, at)
				tt.Frame()
				for i, pos := range positions {
					if got := caretRect(t, st, pos); math.Abs(float64(got.X-want.X)) > 1 {
						t.Errorf("caret at %d, %s starts at %.2f, want %.2f", at, names[i], got.X, want.X)
					}
				}
			}
		})
	}
}

func TestBoldEditingKeepsTextGeometry(t *testing.T) {
	for _, prefix := range []string{"", "2. ", "- ", "> "} {
		t.Run(prefix+"prose", func(t *testing.T) {
			raw := prefix + "Before **多OS 多架构** and **构建频率** after.\n"
			a, tt := writingTest(t, raw)
			st := &a.page.state
			st.Select(len(raw), len(raw))
			tt.Frame()
			samples := []string{"Before", "多OS", "多架构", " and", "构建频率", " after"}
			before := make([]ui.Rect, len(samples))
			for i, s := range samples {
				before[i] = caretRect(t, st, strings.Index(raw, s))
			}
			for _, word := range []string{"多架构", "构建频率"} {
				at := strings.Index(raw, word) + len("构")
				st.Select(at, at)
				tt.Frame()
				for i, sample := range samples {
					if got := caretRect(t, st, strings.Index(raw, sample)); got != before[i] {
						t.Errorf("caret in %s moved %s from %+v to %+v", word, sample, before[i], got)
					}
				}
			}
		})
	}
}

func caretRect(t *testing.T, st *editor.State, at int) ui.Rect {
	t.Helper()
	r, ok := st.Rect(at)
	if !ok {
		t.Fatalf("no caret rectangle at byte %d", at)
	}
	return r
}

func TestHeadingAndListReadingRail(t *testing.T) {
	const raw = "# Heading one\n\n## Heading two\n\n### Heading three\n\nParagraph\n\n- Bullet\n\n1. First\n2. Second\n3. Third\n\n- [ ] Task"
	a, tt := writingTest(t, raw)
	st := &a.page.state
	st.Select(len(raw), len(raw))
	tt.Frame()
	paragraph := caretRect(t, st, strings.Index(raw, "Paragraph"))
	for _, sample := range []string{"Heading one", "Heading two", "Heading three", "- Bullet", "1. First", "2. Second", "3. Third", "- [ ] Task"} {
		at := strings.Index(raw, sample)
		if got := caretRect(t, st, at); math.Abs(float64(got.X-paragraph.X)) > 1 {
			t.Errorf("%q starts at %.2f, want %.2f", sample, got.X, paragraph.X)
		}
	}
	body, _ := tt.Find("Note body")
	for _, sample := range []string{"- Bullet", "1. First", "2. Second", "3. Third", "- [ ] Task"} {
		row := caretRect(t, st, strings.Index(raw, sample))
		markerInkX(t, tt.Image(), body, row, paragraph.X)
	}

	secondMarker := strings.Index(raw, "2. Second")
	secondBody := strings.Index(raw, "Second")
	resting := caretRect(t, st, secondBody)
	markerRow := caretRect(t, st, secondMarker)
	restingInk := markerInkX(t, tt.Image(), body, markerRow, paragraph.X)
	st.Select(secondMarker+1, secondMarker+1)
	tt.Frame()
	if got := caretRect(t, st, secondMarker); math.Abs(float64(got.X-paragraph.X)) > 1 {
		t.Errorf("editable marker starts at %.2f, want %.2f", got.X, paragraph.X)
	}
	// Move the caret to the separator so it doesn't cover the first digit.
	st.Select(secondMarker+2, secondMarker+2)
	tt.Frame()
	if editingInk := markerInkX(t, tt.Image(), body, markerRow, paragraph.X); math.Abs(float64(editingInk-restingInk)) > 1 {
		t.Errorf("the second marker shifted from pixel %d to %d", restingInk, editingInk)
	}
	for _, sample := range []string{"First", "Second", "Third"} {
		if got := caretRect(t, st, strings.Index(raw, sample)); math.Abs(float64(got.X-resting.X)) > 1 {
			t.Errorf("%q starts at %.2f while editing the marker, want %.2f", sample, got.X, resting.X)
		}
	}
}

func markerInkX(t *testing.T, pixels *image.RGBA, body, row ui.Rect, rail float32) int {
	t.Helper()
	x, y := int(body.X+rail), int(body.Y+row.Y)
	base := pixels.RGBAAt(x-4, y+2)
	for col := x - 4; col < x+12; col++ {
		for yy := y + 2; yy < y+int(row.H)-2; yy++ {
			if pixels.RGBAAt(col, yy) != base {
				// The glyph's left side bearing can put its ink inside the rail.
				if col < x-1 || col > x+3 {
					t.Errorf("marker ink starts at pixel %d, expected near rail %d", col, x)
				}
				return col
			}
		}
	}
	t.Errorf("no marker ink near rail %d in row %+v", x, row)
	return x
}

func TestNestedListEditingKeepsReadingGrid(t *testing.T) {
	const raw = "- Parent\n  1. First\n  2. Second\n     continuation\n  3. Third\n\n  - [ ] Task"
	a, tt := writingTest(t, raw)
	st := &a.page.state
	st.Select(len(raw), len(raw))
	tt.Frame()
	body, _ := tt.Find("Note body")
	rail := caretRect(t, st, 0).X + listIndent
	for _, sample := range []string{"1. First", "2. Second", "3. Third", "- [ ] Task"} {
		row := caretRect(t, st, strings.Index(raw, sample))
		markerInkX(t, tt.Image(), body, row, rail)
	}
	secondMarker := strings.Index(raw, "2. Second")
	firstBody := strings.Index(raw, "First")
	want := caretRect(t, st, firstBody).X
	st.Select(secondMarker+1, secondMarker+1)
	tt.Frame()
	if got := caretRect(t, st, secondMarker).X; math.Abs(float64(got-rail)) > 1 {
		t.Errorf("editable nested marker starts at %.2f, want %.2f", got, rail)
	}
	for _, sample := range []string{"Second", "continuation", "Third"} {
		if got := caretRect(t, st, strings.Index(raw, sample)).X; math.Abs(float64(got-want)) > 1 {
			t.Errorf("%q starts at %.2f, want %.2f", sample, got, want)
		}
	}
}

func TestATXHeadingFormattingWaitsForSeparator(t *testing.T) {
	const prefix = "Paragraph\n\n"
	a, tt := writingTest(t, prefix)
	st := &a.page.state
	bodyHeight := caretRect(t, st, 0).H
	st.Select(len(prefix), len(prefix))
	for level := 1; level <= 6; level++ {
		tt.Type("#")
		end := len(prefix) + level
		if a.text != prefix+strings.Repeat("#", level) || st.Selection().Head != end {
			t.Fatalf("level %d: text=%q, caret=%+v", level, a.text, st.Selection())
		}
		if marks := st.Replacements(); len(marks) != 0 {
			t.Fatalf("level %d: replacements=%+v", level, marks)
		}
		if got := caretRect(t, st, end).H; got != bodyHeight {
			t.Fatalf("level %d: caret height=%v, want %v", level, got, bodyHeight)
		}
		if styles := st.LineStyles(); len(styles) != 0 || caretRect(t, st, end).Y-caretRect(t, st, 0).Y != 2*bodyHeight {
			t.Fatalf("level %d: bare heading marker changed row layout, styles=%+v", level, styles)
		}
	}
	for range 4 {
		tt.Key(0, ui.KeyBackspace)
	}
	if a.text != prefix+"##" {
		t.Fatalf("backspace through bare hashes: %q", a.text)
	}
	tt.Type(" ")
	marks := st.Replacements()
	if len(marks) != 1 || marks[0].Start != len(prefix) || marks[0].End != len(prefix)+3 || marks[0].Text != "" {
		t.Fatalf("committed H2 replacements=%+v", marks)
	}
	if got := caretRect(t, st, len(a.text)).H; got != theme.HeadingHeight[1] {
		t.Fatalf("committed H2 caret height=%v, want %v", got, theme.HeadingHeight[1])
	}
	if got := caretRect(t, st, len(a.text)).Y - caretRect(t, st, 0).Y; got != 2*bodyHeight+headingBefore[1] {
		t.Fatalf("committed H2 row offset=%v", got)
	}
	tt.Key(0, ui.KeyBackspace)
	if a.text != prefix || st.Selection().Head != len(prefix) {
		t.Fatalf("backspace committed H2: text=%q, caret=%+v", a.text, st.Selection())
	}
	tt.Type("### ")
	tt.Key(0, ui.KeyBackspace)
	if a.text != prefix || st.Selection().Head != len(prefix) {
		t.Fatalf("backspace committed H3: text=%q, caret=%+v", a.text, st.Selection())
	}
}

func TestHeadingDelimiterRevealsAtPrefixStart(t *testing.T) {
	const raw = "## Heading\n\nNext"
	a, tt := writingTest(t, raw)
	st := &a.page.state
	title := strings.Index(raw, "Heading")
	st.Select(len(raw), len(raw))
	tt.Frame()
	want := caretRect(t, st, title)
	for at := 0; at <= title; at++ {
		st.Select(at, at)
		tt.Frame()
		got := caretRect(t, st, title)
		if at == 0 {
			if got.X <= want.X || got.Y != want.Y || got.H != want.H {
				t.Errorf("revealing prefix moved title from %+v to %+v", want, got)
			}
		} else if got != want {
			t.Errorf("caret at %d moved title from %+v to %+v", at, want, got)
		}
	}
}

func TestReadingColumnBlockEdges(t *testing.T) {
	const raw = "Paragraph\n\n> Quote\n\n---\n\n```go\ncode\n```\n\n| A | B |\n| --- | --- |\n| C | D |\n\nEnd"
	a, tt := writingTest(t, raw)
	st := &a.page.state
	st.Select(len(raw), len(raw))
	tt.Frame()
	body, _ := tt.Find("Note body")
	left := int(body.X + caretRect(t, st, 0).X)
	right := int(body.X+body.W) - 16
	pixels := tt.Image()
	base := pixels.RGBAAt(right+4, int(body.Y))
	for _, block := range []struct {
		start string
		end   string
	}{{"> Quote", "> Quote"}, {"---", "---"}, {"```go", "code"}, {"| A |", "| C |"}} {
		first := caretRect(t, st, strings.Index(raw, block.start))
		last := caretRect(t, st, strings.Index(raw, block.end))
		minX, maxX := right+5, left-5
		for y := int(body.Y + first.Y); y < int(body.Y+last.Y+last.H); y++ {
			for x := left - 4; x <= right+4; x++ {
				if pixels.RGBAAt(x, y) != base {
					minX, maxX = min(minX, x), max(maxX, x+1)
				}
			}
		}
		if math.Abs(float64(minX-left)) > 1 || math.Abs(float64(maxX-right)) > 1 {
			t.Errorf("%q spans X %d–%d, want %d–%d", block.start, minX, maxX, left, right)
		}
	}
}

func TestCodeBlockWrapKeepsRightPadding(t *testing.T) {
	const packages = `"@dshwork/brand-oss", "@dshwork/artifact-annotations", "@dshwork/oss-telemetry"`
	const url = `"https://artifacts-keeper.zenlix.internal/dsh-plugins"`
	const comment = "// 消费 OSS 已发布 npm 制品（按版本锁定，零源码拷贝）"
	lines := append(make([]string, 9), packages+", "+url+", "+packages, strings.Repeat(comment+" ", 4))
	for i := range 9 {
		lines[i] = "{}"
	}
	code := strings.Join(lines, "\n")
	for _, tc := range []struct {
		name      string
		width     int
		zoom      int
		note      string
		editFence bool
	}{
		{"desktop", 920, 0, "```json\n" + code + "\n```", false},
		{"narrow", 440, 0, "```json\n" + code + "\n```", false},
		{"edited fence", 440, 0, "```json " + packages + " " + url + "\n" + code + "\n```", true},
		{"zoomed", 440, 3, "```json\n" + code + "\n```", false},
		{"indented", 440, 0, "    " + strings.ReplaceAll(code, "\n", "\n    "), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, tc.note+"\n\nAfter")
			a.zoomStep = tc.zoom
			tt.SetSize(tc.width, 1400)
			tt.Frame()
			body, ok := tt.Find("Note body")
			if !ok || len(a.page.decoration.boxes) != 1 {
				t.Fatal("missing code block or editor")
			}
			scale := zoomFactors[actualSizeIndex+tc.zoom]
			measure := readingColumnWidth(body.W / scale)
			left := body.X + readingColumnLeft*scale
			right := left + measure*scale
			st := &a.page.state
			buf := st.Buffer.Snapshot()
			starts := []int{strings.LastIndex(tc.note, packages), strings.Index(tc.note, comment)}
			if tc.editFence {
				tt.ClickAt(left+4, body.Y+5)
				st.Select(4, 4)
				tt.Frame()
				if !st.Focused() {
					t.Fatal("opening fence is not being edited")
				}
				starts = append(starts, 0)
			}
			pixels := tt.Image()
			outside := int(math.Ceil(float64(right + scale)))
			base := pixels.RGBAAt(outside, int(body.Y))
			block := a.page.decoration.boxes[0]
			firstRow := caretRect(t, st, buf.LineStart(block.first))
			lastRow := caretRect(t, st, buf.LineEnd(block.last))
			top, bottom := firstRow.Y, lastRow.Y+lastRow.H
			if block.padded {
				top -= codePaddingY
				bottom += codePaddingY
			}
			for y := max(int(body.Y), int(body.Y+top*scale)); y < int(body.Y+bottom*scale); y++ {
				for x := outside; x < int(body.X+body.W); x++ {
					if pixels.RGBAAt(x, y) != base {
						t.Fatalf("ink beyond the right border at (%d, %d)", x, y)
					}
				}
			}
			for _, start := range starts {
				line := buf.LineOf(start)
				first := caretRect(t, st, buf.LineStart(line))
				last := caretRect(t, st, buf.LineEnd(line))
				if last.Y <= first.Y {
					t.Fatalf("line %d did not wrap", line)
				}

				top := int(math.Ceil(float64(body.Y + first.Y*scale)))
				if start == 0 {
					// Skip the rounded top edge of the box when the fence is visible.
					top += int(math.Ceil(float64(7 * scale)))
				}
				bottom := int(math.Floor(float64(body.Y + (last.Y+last.H)*scale)))
				padStart := int(math.Ceil(float64(right - (codeBlockRightPad-2)*scale)))
				padEnd := int(math.Floor(float64(right - 2*scale)))
				if bottom > int(body.Y+body.H) || padEnd <= padStart ||
					start != 0 && darkInk(pixels, image.Rect(int(left), top, padStart, bottom)).Empty() {
					t.Fatalf("line %d lacks visible text or padding: body=%+v first=%+v last=%+v scan=%d:%d", line, body, first, last, top, bottom)
				}
				for y := top; y < bottom; y++ {
					for x := padStart; x < padEnd; x++ {
						if pixels.RGBAAt(x, y) != base {
							t.Fatalf("ink in the inner padding at (%d, %d)", x, y)
						}
					}
				}
				for i := range buf.Line(line) {
					caret := caretRect(t, st, buf.LineStart(line)+i)
					if caret.X > readingColumnLeft+measure-codeBlockRightPad+1 {
						t.Fatalf("line %d caret at %.2f intrudes into the right padding", line, caret.X)
					}
				}
			}
		})
	}
}

func TestInlineCodeAtCaretBoundary(t *testing.T) {
	a, tt := writingTest(t, "")
	const source = "只通过`overplay`和`patch`"
	page := a.page
	st := &page.state
	tt.Type(strings.TrimSuffix(source, "`"))
	tt.Type("`")
	if st.Buffer.String() != source || st.Cursor() != len(source) {
		t.Fatalf("typed source %q at %d", st.Buffer.String(), st.Cursor())
	}

	font := inlineCodeFont(st.Font)
	for _, label := range []string{"overplay", "patch"} {
		width, _ := ui.ShapeText(label, font, 0).Size()
		if !slices.ContainsFunc(st.Replacements(), func(r editor.Replacement) bool {
			return r.Label == label && r.Content != nil && r.Width == width+2*inlineCodePad
		}) {
			t.Errorf("missing padded monospace pill for %q", label)
		}
	}
	if len(page.decoration.codeBackgrounds) != 0 {
		t.Fatal("editing background painted with caret outside the code span")
	}

	start := strings.LastIndex(source, "`patch")
	end := len(source)
	assertEditing := func(at int) {
		t.Helper()
		if st.Cursor() != at {
			t.Fatalf("cursor = %d, want %d", st.Cursor(), at)
		}
		_, height := ui.ShapeText("patch", font, 0).Size()
		want := codeBackground{start: start + 1, end: end - 1, height: height}
		if backgrounds := page.decoration.codeBackgrounds; !slices.Equal(backgrounds, []codeBackground{want}) || len(st.TextBackgrounds) != 0 {
			t.Fatalf("editing backgrounds = %+v, want compact code background %+v", backgrounds, want)
		}
	}

	tt.Key(0, ui.KeyLeft)
	assertEditing(end - 1)
	st.Select(start, start)
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	assertEditing(start + 1)

	st.Select(end, end)
	tt.Frame()
	if err := tt.Click("patch"); err != nil {
		t.Fatal(err)
	}
	assertEditing(end - 1)
	body, ok := tt.Find("Note body")
	left, leftOK := st.Rect(start + 1)
	right, rightOK := st.Rect(end - 1)
	if !ok || !leftOK || !rightOK {
		t.Fatal("missing edited code bounds")
	}
	_, height := ui.ShapeText("patch", font, 0).Size()
	top := body.Y + left.Y + (left.H-height)/2
	pixels := tt.Image()
	ink, fill := 0, 0
	surface := theme.Classic.UI.SurfaceHover
	for y := int(math.Ceil(float64(top))) + 1; y < int(top+height)-1; y++ {
		for x := int(body.X+left.X) + 1; x < int(body.X+right.X)-1; x++ {
			pixel := pixels.RGBAAt(x, y)
			if pixel.R < 140 && pixel.G < 140 && pixel.B < 140 {
				ink++
			}
			if pixel.R == surface.R && pixel.G == surface.G && pixel.B == surface.B {
				fill++
			}
		}
	}
	if ink == 0 || fill == 0 {
		t.Fatalf("edited inline code should paint text over its tint: ink=%d, tint=%d", ink, fill)
	}
	tt.Type("!")
	if got := st.Buffer.String(); got != source[:end-1]+"!`" {
		t.Fatalf("typed inside pill: %q", got)
	}

	st.Run(editor.Undo)
	st.Select(end, end)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	if got := st.Buffer.String(); got != source[:end-1] || st.Cursor() != end-1 {
		t.Fatalf("backspace removed more than the closing backtick: %q at %d", got, st.Cursor())
	}
}

func TestManualDraftSavesStayOutOfCollaboration(t *testing.T) {
	app, tt, timelines := collaborationTest(t, "original", true)
	if err := app.files.Create("B.md", "other"); err != nil {
		t.Fatal(err)
	}
	if err := app.scan(); err != nil {
		t.Fatal(err)
	}
	app.page.state.Select(len("original"), len("original"))
	tt.Type(" typed")
	deadline := time.Now().Add(3 * time.Second)
	for app.draft.State().Dirty && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assertSaved := func(path, want string) {
		t.Helper()
		if body, err := app.files.Read(path); err != nil || body != want {
			t.Fatalf("saved Markdown at %s: %q %v, want %q", path, body, err, want)
		}
		if events, err := timelines.Events(path); err != nil || len(events) != 0 {
			t.Fatalf("manual draft timeline at %s: %+v %v", path, events, err)
		}
	}
	assertSaved("A.md", "original typed")
	tt.Key(commandKey(), ui.KeyZ)
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	assertSaved("A.md", "original")

	app.page.state.Select(len("original"), len("original"))
	tt.Type(" before switching")
	if err := app.open("B.md"); err != nil {
		t.Fatal(err)
	}
	assertSaved("A.md", "original before switching")

	tt.Frame()
	app.page.state.Select(len("other"), len("other"))
	tt.Type(" before blur")
	app.page.inputMethod.UnmarkText()
	if err := app.FinishEditing(); err != nil {
		t.Fatal(err)
	}
	assertSaved("B.md", "other before blur")
	tt.Key(commandKey(), ui.KeyBackslash)
	if _, ok := tt.Find("划词即可添加评论"); !app.collabOpen || !ok || len(app.events) != 0 {
		t.Fatalf("expected an empty collaboration stream: %+v", app.events)
	}
}
