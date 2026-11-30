package ui

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func writingTest(t *testing.T, body string) (*App, *ui.Tester) {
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
	return app, ui.NewTester(app.View, 920, 740)
}

func TestDocumentTypesetting(t *testing.T) {
	raw := "# 一\n\n## 二\n\n### 三\n\n#### 四\n\n##### 五\n\n###### 六\n\n~~河岸~~ <u>旧码头</u> 和 `hello`\n\n> 引用\n> 第二行\n\n---\n\n```go\nfunc main() {}\n```\n"
	app, tt := writingTest(t, raw)
	p := app.page
	tt.Key(commandKey(), ui.KeyEnd)
	for i, want := range theme.HeadingSize {
		found := false
		for _, s := range p.state.LineStyles() {
			if s.Line == 2*i && s.Font.Size == want && s.Font.Weight == 700 && s.Font.Family == theme.ProseFont {
				found = true
			}
		}
		if !found {
			t.Fatal("heading", i, p.state.LineStyles())
		}
	}
	if len(p.decoration.marks) != 2 || !p.decoration.marks[1].under || len(p.decoration.boxes) != 1 || len(p.decoration.rails) != 1 || len(p.inputMethod.gutters) != 1 {
		t.Fatal("missing document decorations", p.decoration, p.inputMethod.gutters)
	}
	labels := map[string]bool{}
	for _, r := range p.state.Replacements() {
		labels[r.Label] = true
	}
	if !labels["分隔线"] || !labels["hello"] {
		t.Fatal("missing divider or code span", labels)
	}
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, _ := app.files.Read("A.md"); got != raw {
		t.Fatal("styles changed Markdown", got)
	}
}

func TestDocumentListEditing(t *testing.T) {
	for _, tc := range []struct{ name, src, after string }{
		{"bullet", "- 桥下", "- 桥下\n- "}, {"number", "8. 记录", "8. 记录\n9. "}, {"checked", "- [x] 完成", "- [x] 完成\n- [ ] "}, {"quote", "> 记录", "> 记录\n> "}, {"nested", "> - 现场", "> - 现场\n> - "}, {"exit", "- [ ] ", ""}, {"fence", "```\n- 原样", "```\n- 原样\n"},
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
	tt.Type("回听")
	if a.text != "- [ ] 回听" {
		t.Fatal(a.text)
	}
	a.page.inputMethod.ReplaceText(nil, "\n")
	tt.Frame()
	if a.text != "- [ ] 回听\n- [ ] " {
		t.Fatal("native continuation", a.text)
	}
	a.page.inputMethod.ReplaceText(nil, "\n")
	tt.Frame()
	if a.text != "- [ ] 回听\n\n" {
		t.Fatal("native exit", a.text)
	}
}

func TestParagraphAfterListOrQuote(t *testing.T) {
	for _, tc := range []struct {
		begin, prefix string
		parent        parser.Kind
	}{
		{"- [x] 回听", "", parser.Root},
		{"1. 回听", "", parser.Root},
		{"> 回听", "", parser.Root},
		{"> - 回听", "> ", parser.Quote},
		{"> > 回听", "> ", parser.Quote},
	} {
		t.Run(tc.begin, func(t *testing.T) {
			a, tt := writingTest(t, tc.begin)
			a.page.state.Select(len(tc.begin), len(tc.begin))
			tt.Key(0, ui.KeyEnter)
			tt.Key(0, ui.KeyEnter)
			tt.Type("回到河岸。")
			want := tc.begin + "\n" + strings.TrimSpace(tc.prefix) + "\n" + tc.prefix + "回到河岸。"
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
	if _, ok := tt.Find("标记为完成"); !ok {
		t.Fatal("empty task has no checkbox")
	}
	tt.Type("到河岸")
	tt.Key(0, ui.KeyEnter)
	count := 0
	for _, r := range p.state.Replacements() {
		if r.Label == "标记为完成" {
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
	expected := ui.ShapeRichText(spans, p.state.Font, 678).Caret(len("Here is MMMMM WWWWW and ")).X
	if math.Abs(float64(x-expected)) > 1 {
		t.Fatalf("strike starts at %g, formatted text starts at %g", x, expected)
	}
}

func TestCommandsAndCompositionOnRenderedContent(t *testing.T) {
	raw := "开头\n## 次标题\n\n| 甲 | 乙 |\n| --- | --- |\n| 一 | 二 |\n\n[结尾](#结尾)\n\n## 结尾\n"
	a, tt := writingTest(t, raw)
	p := a.page
	at := strings.Index(raw, "次标题")
	p.state.Select(at, at)
	tt.Frame()
	tt.Command("delete")
	if !strings.HasPrefix(a.text, "开头\n次标题") {
		t.Fatal("command joined lines", a.text)
	}
	p.state.Select(0, 0)
	p.inputMethod.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	tt.Frame()
	if err := tt.Click("乙"); err != nil {
		t.Fatal(err)
	}
	if p.inputMethod.marked != nil {
		t.Fatal("table click left composition active")
	}
	p.inputMethod.ReplaceText(nil, "丙")
	tt.Frame()
	if !strings.Contains(a.text, "丙乙") || !strings.HasPrefix(a.text, "ni开头") {
		t.Fatal(a.text)
	}
	p.state.Select(0, 0)
	p.inputMethod.SetMarkedText(nil, "hao", ui.TextInputRange{Start: 3, End: 3})
	tt.Frame()
	a.follow("#结尾", ui.Services{})
	p.inputMethod.ReplaceText(nil, "末")
	tt.Frame()
	if !strings.Contains(a.text, "## 末结尾") || p.inputMethod.marked != nil {
		t.Fatal(a.text)
	}
}

func TestDesktopFileMenuSurvivesPointerMove(t *testing.T) {
	for _, list := range []bool{false, true} {
		a, tt := writingTest(t, "一段正文")
		a.showHome()
		a.list = list
		tt.Frame()
		card, ok := tt.Find("A.md")
		if !ok {
			t.Fatal("missing note")
		}
		tt.Move(card.X+8, card.Y+8)
		if err := tt.Click("A.md 的操作"); err != nil {
			t.Fatal(err)
		}
		r, ok := tt.Find("重命名")
		if !ok {
			t.Fatal("missing menu")
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		if !a.dialog.open || a.dialog.kind != renameItem {
			t.Fatal("menu vanished", list)
		}
	}
}

func TestDocumentInlineCommands(t *testing.T) {
	a, tt := writingTest(t, "雨声")
	p := a.page
	for _, tc := range []struct {
		key  ui.Key
		mods ui.Modifiers
		want string
	}{{ui.KeyB, commandKey(), "**雨声**"}, {ui.KeyI, commandKey(), "*雨声*"}, {ui.KeyE, commandKey(), "`雨声`"}, {ui.KeyU, commandKey(), "<u>雨声</u>"}, {ui.KeyS, commandKey() | ui.Shift, "~~雨声~~"}} {
		p.state.Select(0, len("雨声"))
		tt.Key(tc.mods, tc.key)
		if a.text != tc.want {
			t.Fatalf("got %q want %q", a.text, tc.want)
		}
		tt.Key(tc.mods, tc.key)
		if a.text != "雨声" {
			t.Fatal("toggle failed", a.text)
		}
	}
}

func TestStrikethroughKeepsCompleteRunes(t *testing.T) {
	a, tt := writingTest(t, "~好~ 和 ~~取消~~\n")
	st := &a.page.state
	st.GoTo(editor.Pos{Line: 1})
	tt.Frame()
	if len(a.page.decoration.marks) != 2 {
		t.Fatal("missing strike")
	}
	for _, m := range a.page.decoration.marks {
		v := st.Buffer.Slice(m.start, m.end)
		if v != "好" && v != "取消" {
			t.Fatal(v)
		}
	}
}

func TestLocalDocumentImageAndFootnote(t *testing.T) {
	raw := "# 图像\n\n![岸线](岸线.svg)\n\n参见脚注[^1]。\n\n[^1]: 桥南。\n"
	a, tt := writingTest(t, raw)
	err := os.WriteFile(filepath.Join(a.files.Dir(), "岸线.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><rect width="120" height="60" fill="#445566"/></svg>`), 0600)
	if err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	tt.Frame()
	var width float32
	for _, r := range a.page.state.Replacements() {
		if r.Label == "岸线" {
			width = r.Width
		}
	}
	if width != 120 {
		t.Fatalf("image width %v", width)
	}
	if err := tt.Click("脚注 1"); err != nil {
		t.Fatal(err)
	}
	if a.page.state.Cursor() != strings.Index(raw, "[^1]:") {
		t.Fatal("footnote led elsewhere", a.page.state.Cursor())
	}
	if a.text != raw {
		t.Fatal(a.text)
	}
}
