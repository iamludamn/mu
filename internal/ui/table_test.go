package ui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

func TestDocumentTableGrid(t *testing.T) {
	const detail = "The last stars faded over the eastern ridge"
	const src = "# Log\n\n| Station | Observation | UTC |\n| --- | --- | ---: |\n| River | " + detail + " | 05:08 |\n| Hill | Fog | 05:12 |\n"
	app, tt := writingTest(t, src)
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing cell %q", label)
		}
		return r
	}
	geometry := func() ui.Rect {
		t.Helper()
		first, description, last := bounds("Station"), bounds("Observation"), bounds("UTC")
		row, next := bounds(detail), bounds("Fog")
		if description.W <= first.W || description.W <= last.W || row.X != description.X || row.W != description.W || next.X != row.X || next.W != row.W {
			t.Fatalf("column widths or alignment: %+v %+v %+v / %+v %+v", first, description, last, row, next)
		}
		if body := bounds("Note body"); last.X+last.W > body.X+body.W {
			t.Fatalf("last column exceeds the page: %+v, %+v", last, body)
		}
		return row
	}
	wide := geometry()
	shortHeight := bounds("Fog").H
	header, body := bounds("Station"), bounds("River")
	scheme := theme.Classic.UI
	im := tt.Image()
	x := int(header.X) + 3
	want := scheme.Background
	for _, cell := range []ui.Rect{header, body} {
		if px := im.RGBAAt(x, int(cell.Y+cell.H/2)); px != (color.RGBA{R: want.R, G: want.G, B: want.B, A: 255}) {
			t.Fatalf("cell fill %v, want %v", px, want)
		}
	}
	line := scheme.Border
	if px := im.RGBAAt(x, int(body.Y)-1); px != (color.RGBA{R: line.R, G: line.G, B: line.B, A: 255}) {
		t.Fatalf("horizontal rule %v, want %v", px, line)
	}
	columnX, rowY := int(header.X+header.W)-1, int(header.Y)+3
	if px := im.RGBAAt(columnX, rowY); px != im.RGBAAt(x, int(body.Y)-1) || im.RGBAAt(columnX-1, rowY) == px || im.RGBAAt(columnX+1, rowY) == px {
		t.Fatal("column divider must be one pixel wide and match the horizontal rule")
	}
	tt.SetSize(340, 740)
	if narrow := geometry(); narrow.H <= wide.H || narrow.W >= wide.W {
		t.Fatalf("expected a wrapped row: wide %+v, narrow %+v", wide, narrow)
	}
	if h := bounds("Fog").H; h != shortHeight {
		t.Fatalf("short values, including the timestamp, should fit on one line: %v vs %v", h, shortHeight)
	}
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if body, err := app.files.Read("A.md"); err != nil || body != src {
		t.Fatal("viewing the table changed its Markdown", err)
	}
}

func TestTableInlineFaces(t *testing.T) {
	doc := parser.New(parser.GFM)
	doc.Set("| Notes |\n| --- |\n| **Steady *wind*** and `NNE` |\n")
	for i := 1; i < doc.Len(); i++ {
		if doc.Block(i).Kind != parser.TableCell {
			continue
		}
		in := doc.Inlines(i)
		if !strings.Contains(inlineText(in), "wind") {
			continue
		}
		face := ui.Span{Font: theme.TableFont, Size: tableSize, Weight: 400}
		spans := tableSpans(nil, in, 0, len(in), face)
		if len(spans) != 4 || spans[0].Weight != 700 || spans[1].Text != "wind" || !spans[1].Italic || spans[1].Weight != 700 ||
			spans[2].Weight != 400 || spans[2].Italic || spans[3].Font != theme.Mono {
			t.Fatalf("unexpected inline styles: %+v", spans)
		}
		return
	}
	t.Fatal("missing table body")
}

func TestInsertTableAndEditAcrossCells(t *testing.T) {
	app, tt := writingTest(t, "正文\n")
	tt.Key(commandKey(), ui.KeyK)
	tt.Type("表格")
	tt.Key(0, ui.KeyEnter)
	if app.page.cell == nil {
		t.Fatal("insert command did not open a cell")
	}
	tt.Type("项目")
	tt.Key(0, ui.KeyTab)
	tt.Type("状态")
	tt.Key(0, ui.KeyEnter)
	tt.Type("开发|中")
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Type("记录")
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyTab)
	tt.Type("下一项")
	tt.Key(0, ui.KeyEscape)
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	body, err := app.files.Read("A.md")
	if err != nil || !strings.Contains(body, "| 项目 | 状态 |\n| --- | --- |\n| 记录 | 开发\\|中 |\n| 下一项 |  |") || !strings.Contains(body, "正文") {
		t.Fatalf("saved table %q (%v)", body, err)
	}
}

func TestTableColumnMenuAndShortRows(t *testing.T) {
	const src = "# 标题\n\n| A | B | C |\n| :--- | ---: | --- |\n| One |\n\n尾声"
	app, tt := writingTest(t, src)
	if err := tt.RightClick("B"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Insert column right"); err != nil {
		t.Fatal(err)
	}
	tt.Type("新列")
	tt.Key(0, ui.KeyEnter)
	tt.Type("数据")
	if !strings.Contains(app.text, "| A | B | 新列 | C |\n| :--- | ---: | --- | --- |\n| One |  | 数据 |  |") {
		t.Fatal(app.text)
	}
}

func TestEditShortTableRowAndCompose(t *testing.T) {
	const src = "# 表格\n\n| A | B | C |\n| :--- | ---: | --- |\n| One |\n\n尾声"
	app, tt := writingTest(t, src)
	if err := tt.Click("Row 2, column 2"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	if app.text != src {
		t.Fatal("navigation changed a short row", app.text)
	}
	tt.Compose("zhi", 3)
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if app.text != src {
		t.Fatal("saved uncommitted composition", app.text)
	}
	tt.Type("值")
	if !strings.Contains(app.text, "| One |  | 值 |") {
		t.Fatal(app.text)
	}
	if err := tt.RightClick("One"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete column"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(app.text, "| B | C |\n| ---: | --- |\n|  | 值 |") {
		t.Fatal(app.text)
	}
	if err := tt.RightClick("值"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete row"); err != nil {
		t.Fatal(err)
	}
	if app.text != "# 表格\n\n| B | C |\n| ---: | --- |\n\n尾声" {
		t.Fatal(app.text)
	}
}

func TestEditTableCellDoesNotJitterOrScrollDuringCompose(t *testing.T) {
	const src = "# Glossary\n\n| 术语（Term） | 说明 |\n| --- | --- |\n| DSHWork（DW） | 箴理科技基于 DSH 构建 |\n| Cordis | DSH 底层的插件与依赖注入内核框架，负责插件生命周期管理、服务注入与事件通信，上游核心能力与企业扩展能力均运行在同一宿主进程中。 |\n"
	_, tt := writingTest(t, src)
	if err := tt.Click("箴理科技基于 DSH 构建"); err != nil {
		t.Fatal(err)
	}
	r, ok := tt.Find("Edit table cell")
	if !ok {
		t.Fatal("missing cell editor")
	}
	// Sample the untouched left prefix ("箴理") inside the edited cell across
	// IME composition steps and commits; it must not bounce vertically.
	samplePrefix := func() []byte {
		cur, ok := tt.Find("Edit table cell")
		if !ok {
			t.Fatal("missing cell editor")
		}
		if cur != r {
			t.Fatalf("cell editor rect changed from %+v to %+v", r, cur)
		}
		im := tt.Image()
		x0, x1 := int(cur.X)+6, int(cur.X)+50
		y0, y1 := int(cur.Y)+2, int(cur.Y+cur.H)-2
		out := make([]byte, 0, (x1-x0)*(y1-y0)*4)
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				px := im.RGBAAt(x, y)
				out = append(out, px.R, px.G, px.B, px.A)
			}
		}
		return out
	}
	tt.Key(0, ui.KeyEnd)
	base := samplePrefix()
	steps := []func(){
		func() { tt.Compose("d", 1) },
		func() { tt.Type("的") },
		func() { tt.Compose("q", 1) },
		func() { tt.Compose("qi", 2) },
		func() { tt.Compose("qi'y", 4) },
		func() { tt.Type("企业") },
	}
	for i, step := range steps {
		step()
		got := samplePrefix()
		diff := 0
		for j := range base {
			if base[j] != got[j] {
				diff++
			}
		}
		if diff > 0 {
			t.Fatalf("step %d shifted cell text (%d differing channel bytes)", i, diff)
		}
	}
}

func TestTableCellBoldCaretAndSave(t *testing.T) {
	const src = "| Notes |\n| --- |\n|  |\n"
	app, tt := writingTest(t, src)
	if err := tt.Click("Row 2, column 1"); err != nil {
		t.Fatal(err)
	}
	tt.Key(commandKey(), ui.KeyB)
	if _, ok := tt.Find("Style status: Bold"); !ok {
		t.Fatal("missing Bold cue")
	}
	tt.Type("重点")
	tt.Key(commandKey(), ui.KeyB)
	if _, ok := tt.Find("Style status: Bold off"); !ok {
		t.Fatal("missing Bold off cue")
	}
	tt.Type("结束")
	tt.Key(commandKey(), ui.KeyS)
	want := strings.Replace(src, "|  |", "| **重点**结束 |", 1)
	if body, err := app.files.Read("A.md"); err != nil || body != want {
		t.Fatalf("saved %q (%v), want %q", body, err, want)
	}
	tt.Key(commandKey(), ui.KeyK)
	if !app.dialog.open {
		t.Fatal("Cmd+K did not open the palette from the cell")
	}
}

func TestTableCellToggleSelectedStyle(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  ui.Key
		mods ui.Modifiers
		raw  string
		want string
	}{
		{"bold", ui.KeyB, 0, "重点", "**重点**"},
		{"italic", ui.KeyI, 0, "重点", "*重点*"},
		{"underline", ui.KeyU, 0, "重点", "<u>重点</u>"},
		{"code", ui.KeyE, 0, "重点", "`重点`"},
		{"code with backticks", ui.KeyE, 0, "`重点`", "`` `重点` ``"},
		{"strikethrough", ui.KeyS, ui.Shift, "重点", "~~重点~~"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const src = "| Notes |\n| --- |\n|  |\n"
			app, tt := writingTest(t, src)
			if err := tt.Click("Row 2, column 1"); err != nil {
				t.Fatal(err)
			}
			tt.Type(tc.raw)
			tt.Key(commandKey(), ui.KeyA)
			tt.Key(commandKey()|tc.mods, tc.key)
			if got := app.page.cell.text; got != tc.want {
				t.Fatalf("wrapped %q, want %q", got, tc.want)
			}
			tt.Key(commandKey()|tc.mods, tc.key)
			if got := app.page.cell.text; got != tc.raw {
				t.Fatalf("unwrapped %q, want %q", got, tc.raw)
			}
			tt.Key(commandKey(), ui.KeyZ)
			if got := app.page.cell.text; got != tc.want {
				t.Fatalf("undo restored %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTableCellLineBreakRoundTrip(t *testing.T) {
	const src = "| Notes | Other |\n| --- | --- |\n| First | Marker |\n| Next | row |\n"
	app, tt := writingTest(t, src)
	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		return r
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	single := bounds("Marker")
	click("First")
	tt.Key(0, ui.KeyEnd)
	tt.Key(ui.Shift, ui.KeyEnter)
	if field := app.page.cell; field == nil || field.row != 1 || field.text != "First\n" {
		t.Fatalf("Shift+Enter: %+v", field)
	}
	if edited := bounds("Marker"); edited.H <= single.H {
		t.Fatalf("trailing newline did not grow row: %+v vs %+v", edited, single)
	}
	tt.Type("Second")
	edited, following := bounds("Marker"), bounds("Next")
	if edited.H <= single.H {
		t.Fatalf("row did not grow: %+v vs %+v", edited, single)
	}
	tt.Key(0, ui.KeyEscape)
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(src, "First", "First<br>Second", 1)
	if got, err := app.files.Read("A.md"); err != nil || got != want {
		t.Fatalf("saved %q (%v), want %q", got, err, want)
	}
	if read := bounds("Marker"); read != edited || bounds("Next") != following {
		t.Fatalf("leaving the cell changed row geometry: %+v vs %+v", read, edited)
	}
	click("FirstSecond")
	if got := app.page.cell.text; got != "First\nSecond" {
		t.Fatalf("reopened cell = %q", got)
	}
	if reopened := bounds("Marker"); reopened != edited || bounds("Next") != following {
		t.Fatalf("reopening the cell changed row geometry: %+v vs %+v", reopened, edited)
	}
}

func TestTableCellDecodesBreakTagsOutsideCode(t *testing.T) {
	const src = "| Notes | Other |\n| --- | --- |\n| One<BR/>Two<bR />Three<br>`<br>` | Marker |\n"
	app, tt := writingTest(t, src)
	read, ok := tt.Find("Marker")
	if !ok || read.H < 4*tableSize*tableLeading {
		t.Fatalf("mixed break tags did not render on four lines: %+v", read)
	}
	if err := tt.Click("OneTwoThree<br>"); err != nil {
		t.Fatal(err)
	}
	if got := app.page.cell.text; got != "One\nTwo\nThree\n`<br>`" {
		t.Fatalf("decoded %q", got)
	}
}

func TestTableCellCompositionSound(t *testing.T) {
	app, tt := writingTest(t, "| Notes |\n| --- |\n| text |\n")
	app.keySound = keySoundThocky
	var played []keySoundKind
	app.sound.onPlay = func(_ string, kind keySoundKind) {
		played = append(played, kind)
		app.sound.lastAt = time.Time{}
	}
	if err := tt.Click("text"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Compose("n", 1)
	tt.Compose("ni", 2)
	if !slices.Equal(played, []keySoundKind{keyNormal, keyNormal}) {
		t.Fatalf("composition sounds: %v", played)
	}
	tt.Type("你")
	tt.Key(commandKey(), ui.KeyS)
	tt.Key(commandKey(), ui.KeyB)
	if !slices.Equal(played, []keySoundKind{keyNormal, keyNormal, keyNormal}) {
		t.Fatalf("commit and shortcut sounds: %v", played)
	}
}

func TestTableCellPasteLink(t *testing.T) {
	for _, gesture := range []string{"key", "menu", "match style"} {
		t.Run(gesture, func(t *testing.T) {
			const src = "| Notes |\n| --- |\n| 湖畔[散步] |\n"
			const address = "https://example.org/路(a)?name=x&copy;"
			app, tt := writingTest(t, src)
			if err := tt.Click("湖畔[散步]"); err != nil {
				t.Fatal(err)
			}
			tt.Key(commandKey(), ui.KeyA)
			tt.SetClipboard(address)
			want := "[湖畔\\[散步\\]](<https://example.org/路(a)?name=x&amp;copy;>)"
			switch gesture {
			case "key":
				tt.Key(commandKey(), ui.KeyV)
			case "menu":
				tt.Command("paste")
			case "match style":
				tt.Command("pasteAndMatchStyle")
				want = address
			}
			if got := app.text; got != strings.Replace(src, "湖畔[散步]", want, 1) {
				t.Fatalf("paste produced %q", got)
			}
			tt.Command("undo")
			if app.text != src {
				t.Fatalf("undo produced %q", app.text)
			}
		})
	}
}

func TestCellTypingKeepsColumnsStable(t *testing.T) {
	const source = "# Log\n\n| A | B |\n| --- | --- |\n| Example | Value |\n\nAfter"
	_, tt := writingTest(t, source)
	before, ok := tt.Find("B")
	if !ok {
		t.Fatal("missing header")
	}
	if err := tt.Click("Example"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Type("123")
	tt.Frame()
	if after, ok := tt.Find("B"); !ok || after != before {
		t.Fatalf("typing moved adjacent column from %+v to %+v", before, after)
	}
}
