package ui

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestQuoteStaysInPlaceDuringComposition(t *testing.T) {
	// The wrapped paragraph makes the quote's position noticeably different
	// from the estimate the editor has before it measures a new IME buffer.
	note := "# 笔记\n\n" + strings.Repeat("沿河散步的记录和水声。", 10) + "\n\n>" + strings.Repeat("木桥旁有水声", 7)
	app := writingApp(t, note)
	var tt *ui.Tester
	var body ui.Rect
	var want image.Rectangle
	quoteBounds := func() image.Rectangle {
		im := tt.Image()
		x := int(body.X) + readingColumnLeft + int(readingColumnWidth(body.W)) - 3
		canvas := im.RGBAAt(x+10, int(body.Y)+5)
		var tint image.Rectangle
		for y := int(body.Y); y < int(body.Y+body.H); y++ {
			if im.RGBAAt(x, y) != canvas {
				tint = tint.Union(image.Rect(x, y, x+1, y+1))
			}
		}
		return tint
	}
	check := func() {
		if !want.Empty() {
			if got := quoteBounds(); got != want {
				t.Fatalf("quote moved during composition: got %v, want %v", got, want)
			}
		}
	}
	tt = ui.NewTester(func(c *ui.Context) {
		// Inspect the previous rendered frame even when the editor immediately
		// requests another. Checking only the settled image misses the flash.
		check()
		app.View(c)
	}, 720, 900)
	body, _ = tt.Find("Note body")
	at := strings.Index(note, ">") + 1
	app.page.state.Select(at, at)
	tt.Frame()
	want = quoteBounds()
	if want.Empty() {
		t.Fatal("missing quote tint")
	}
	tt.Type("a")
	tt.Compose("ni", 2)
	tt.Compose("nin", 3)
	tt.Type("您")
	check()
	if got := app.page.state.Buffer.String(); got != note[:at]+"a 您 "+note[at:] {
		t.Fatal("expected composition to commit at the caret")
	}
}

func TestCompositionKeepsScrolledParagraphInPlace(t *testing.T) {
	note := strings.Repeat("## 河岸\n\n> 雾刚散开。\n\n- "+strings.Repeat("沿河散步的记录和水声。", 7)+"\n", 16)
	note += "- 正在写\n" + strings.Repeat("### 下一段\n", 3)
	app := writingApp(t, note)
	var checkFrame func()
	tt := ui.NewTester(func(c *ui.Context) {
		if checkFrame != nil {
			checkFrame()
		}
		app.View(c)
	}, 920, 740)
	p := app.page
	at := strings.Index(note, "正在写") + len("正在写")
	p.state.Select(at, at)
	tt.Frame()
	line := p.state.Buffer.Pos(at).Line
	y := func() float64 { return p.state.LineTop(line) - p.state.ScrollY() }
	want := y()
	if p.state.ScrollY() <= 0 || want < 0 || want > p.state.ViewportHeight() {
		t.Fatalf("fixture: scroll %g, caret line y %g", p.state.ScrollY(), want)
	}
	// Sample the quote edges above the caret on every frame, including frames
	// immediately followed by another layout in the same input event.
	body, _ := tt.Find("Note body")
	stripe := func() string {
		im := tt.Image()
		var pixels strings.Builder
		for y := int(body.Y); y < int(body.Y+body.H/2); y++ {
			pixels.WriteByte(im.RGBAAt(int(body.X)+readingColumnLeft+int(readingColumnWidth(body.W))-3, y).R)
		}
		return pixels.String()
	}
	before := stripe()
	checkFrame = func() {
		if stripe() != before {
			t.Fatal("content above the caret moved during composition")
		}
	}
	check := func(step string) {
		t.Helper()
		tt.Frame()
		if delta := y() - want; delta < -1 || delta > 1 {
			t.Errorf("%s: paragraph moved %.1f points", step, delta)
		}
	}
	tt.Compose("s", 1)
	check("first key")
	tt.Compose("shi", 3)
	check("update")
	tt.Type("是")
	check("commit")
	tt.Compose("n", 1)
	check("next composition")
	p.inputMethod.cancel()
	check("cancel")
	checkFrame = nil
	multiline := strings.Repeat("另起一行\n", 12) + "好"
	tt.Compose(multiline, ui.UTF16Len(multiline))
	caret, ok := p.state.Rect(p.state.Cursor())
	if !ok || caret.Y < 0 || float64(caret.Y+caret.H) > p.state.ViewportHeight()+1 {
		t.Fatalf("new composition lines did not scroll into view: %+v", caret)
	}
}

func TestSynchronousCompositionGeometry(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"list", "12. Writing ", " **bold**"},
		{"heading", "## Writing ", " ##"},
		{"quote", "> Writing ", " today"},
		{"wrapped", strings.Repeat("A wrapped paragraph keeps going. ", 5), " today"},
		{"after bold", "**Bold** ", " **more**"},
		{"inside bold", "**Bold ", " text**"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := strings.Repeat("## 河岸\n\n> 雾刚散开。\n\n- "+strings.Repeat("沿河散步的记录和水声。", 7)+"\n\n", 16)
			note := prefix + tc.before + tc.after + "\n\n" + strings.Repeat("下一段。\n\n", 16)
			app := writingApp(t, note)
			tt := ui.NewTester(app.View, 720, 740)
			p := app.page
			in := p.inputMethod
			at := len(prefix + tc.before)
			p.state.Select(at, at)
			tt.Frame()
			bounds := func(r ui.TextInputRange) ui.Rect {
				t.Helper()
				got, used, ok := in.BoundsForRange(r)
				if !ok || used != r {
					t.Fatalf("range %v has no visible bounds (used %v, scroll %.1f)", r, used, p.state.ScrollY())
				}
				return got
			}
			checkFrame := func(before ui.Rect) {
				t.Helper()
				tt.Frame()
				after, ok := p.state.Rect(p.state.Cursor())
				if !ok || before.X-after.X > 1 || after.X-before.X > 1 || before.Y-after.Y > 1 || after.Y-before.Y > 1 || before.H != after.H {
					t.Fatalf("synchronous bounds %+v, after frame %+v", before, after)
				}
			}
			want := bounds(in.Selection().Range)
			if p.state.ScrollY() <= 0 {
				t.Fatal("fixture needs a scrolled viewport")
			}
			for _, s := range []string{"w", "wo", "wo'm"} {
				sel := ui.TextInputRange{Start: len(s), End: len(s)}
				in.SetMarkedText(nil, s, sel)
				got := bounds(in.Selection().Range)
				// Centering can absorb a glyph's advance into the quote padding.
				advances := got.X > want.X || tc.name == "quote" && got.X == want.X
				if !advances || got.Y-want.Y > 1 || want.Y-got.Y > 1 {
					t.Fatalf("composition %q moved from %+v to %+v", s, want, got)
				}
				m, _ := in.MarkedRange()
				if marked := bounds(m); marked.X >= got.X || marked.W <= 1 {
					t.Fatalf("marked range %+v, caret %+v", marked, got)
				}
				checkFrame(got)
				want = got
			}
			in.ReplaceText(nil, "我")
			got := bounds(in.Selection().Range)
			if end := p.state.Cursor(); p.state.Buffer.String()[end-len("我"):end] != "我" {
				t.Fatal("caret should follow the committed character")
			}
			checkFrame(got)
		})
	}
}

func TestSynchronousInputGeometryAcrossRows(t *testing.T) {
	note := "Latin中文\n\n" + strings.Repeat("Body paragraph.\n\n", 24)
	app := writingApp(t, note)
	tt := ui.NewTester(app.View, 540, 560)
	p := app.page
	in := p.inputMethod
	caret := func() ui.Rect {
		t.Helper()
		r := in.Selection().Range
		got, used, ok := in.BoundsForRange(r)
		if !ok || used != r || got.Y < -1 || float64(got.Y+got.H) > p.state.ViewportHeight()+1 {
			t.Fatalf("caret %v is outside the viewport: %+v (ok %v)", r, got, ok)
		}
		return got
	}
	checkFrame := func(before ui.Rect) {
		t.Helper()
		tt.Frame()
		after := caret()
		if before.X-after.X > 1 || after.X-before.X > 1 || before.Y-after.Y > 1 || after.Y-before.Y > 1 {
			t.Fatalf("synchronous caret %+v, after frame %+v", before, after)
		}
	}

	in.SetTextSelection(ui.TextInputRange{Start: 5, End: 5})
	in.ReplaceText(nil, "新")
	if got := p.state.Buffer.String(); !strings.HasPrefix(got, "Latin 新中文") || in.Selection().Range.End != 7 {
		t.Fatalf("spacing commit put the caret at %v, document prefix %q", in.Selection(), p.state.Buffer.Line(0))
	}
	checkFrame(caret())
	in.SetMarkedText(nil, "OS", ui.TextInputRange{Start: 2, End: 2})
	in.UnmarkText()
	if got := p.state.Buffer.Line(0); got != "Latin 新 OS 中文" || in.Selection().Range.End != 10 {
		t.Fatalf("unmark put the caret at %v, line %q", in.Selection(), got)
	}
	checkFrame(caret())

	start := p.state.Buffer.Snapshot().LineStart(4)
	r := in.units(start, start)
	in.SetTextSelection(r)
	composition := strings.Repeat("pinyin ", 18)
	in.SetMarkedText(nil, composition, ui.TextInputRange{Start: 2, End: 2})
	m, _ := in.MarkedRange()
	rect, actual, ok := in.BoundsForRange(m)
	if !ok || actual.Start != m.Start || actual.End <= m.Start || actual.End >= m.End || rect.W <= 1 {
		t.Fatalf("wrapped range %v returned %+v, actual %v, visible %v", m, rect, actual, ok)
	}
	pos := caret()
	if hit, ok := in.IndexForPoint(ui.Point{X: pos.X, Y: pos.Y + pos.H/2}); !ok || hit != m.Start+2 {
		t.Fatalf("caret round-trip got %d, visible %v, want %d", hit, ok, m.Start+2)
	}
	checkFrame(pos)

	line := p.state.Buffer.LineCount() - 4
	at := p.state.Buffer.Snapshot().LineStart(line)
	in.SetTextSelection(in.units(at, at))
	checkFrame(caret())
}

func TestScrolledCompositionKeepsDecorationsOnEveryFrame(t *testing.T) {
	wrapped := strings.Repeat("沿河散步的记录和水声。", 14)
	prefix := strings.Repeat("> "+wrapped+"\n\n- "+wrapped+"\n\n", 14)
	const upperCode = "上方 `north`"
	const lowerCode = "下方 `south`"
	middle := "> 上方引用\n\n" + upperCode + "\n\n正在写\n\n" + lowerCode + "\n\n> 下方引用\n\n"
	for _, tc := range []struct {
		name string
		tail string
	}{
		{"middle", strings.Repeat("- "+wrapped+"\n\n", 12)},
		{"near bottom", "- " + wrapped + "\n\n- " + wrapped + "\n\n- " + wrapped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			note := prefix + middle + tc.tail
			app := writingApp(t, note)
			var checkFrame func()
			tt := ui.NewTester(func(c *ui.Context) {
				if checkFrame != nil {
					checkFrame()
				}
				app.View(c)
			}, 720, 740)
			p := app.page
			at := strings.Index(note, "正在写") + len("正在写")
			p.state.Select(at, at)
			tt.Frame()
			line := p.state.Buffer.Pos(at).Line
			p.state.SetScrollY(p.state.LineTop(line) - p.state.ViewportHeight()/2)
			tt.Frame()
			body, _ := tt.Find("Note body")
			snapshot := p.state.Buffer.Snapshot()
			first, last := p.state.VisibleLines()
			if first < 4 || last >= snapshot.LineCount()-1 {
				t.Fatalf("fixture: visible lines %d–%d of %d", first, last, snapshot.LineCount())
			}
			scroll := p.state.ScrollY()
			caret, _ := p.state.Rect(at)
			left, right := int(body.X)+readingColumnLeft, int(body.X)+readingColumnLeft+int(readingColumnWidth(body.W))
			before := tt.Image()
			// Keep the editable row out of the comparison. Compare the actual
			// pixels of both quotes, both pills, and the surrounding text.
			bands := []image.Rectangle{
				image.Rect(left, int(body.Y), right, int(body.Y+caret.Y)-1),
				image.Rect(left, int(body.Y+caret.Y+caret.H)+1, right, int(body.Y+body.H)),
			}
			for i, content := range []string{upperCode, lowerCode} {
				quote := []string{"上方引用", "下方引用"}[i]
				row, _ := p.state.Rect(strings.Index(note, quote))
				y := int(body.Y + row.Y + row.H/2)
				if !image.Pt(right-3, y).In(bands[i]) || before.RGBAAt(right-3, y) == before.RGBAAt(right+2, y) {
					t.Fatalf("fixture: missing quote fill for %q", quote)
				}
				row, _ = p.state.Rect(strings.Index(note, content))
				codeBand := image.Rect(left, int(body.Y+row.Y), right, int(body.Y+row.Y+row.H))
				if !codeBand.In(bands[i]) || darkInk(before, codeBand).Empty() {
					t.Fatalf("fixture: missing code row for %q", content)
				}
				color := p.decoration.codeColor
				found := false
				for x := left; x < right; x++ {
					px := before.RGBAAt(x, codeBand.Min.Y+codeBand.Dy()/2)
					if px.R == color.R && px.G == color.G && px.B == color.B {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("fixture: missing code pill for %q", content)
				}
			}

			step := ""
			checkFrame = func() {
				got := tt.Image()
				for _, band := range bands {
					for y := band.Min.Y; y < band.Max.Y; y++ {
						for x := band.Min.X; x < band.Max.X; x++ {
							if got.RGBAAt(x, y) != before.RGBAAt(x, y) {
								t.Fatalf("%s: pixel changed at (%d, %d) outside the edited row", step, x, y)
							}
						}
					}
				}
			}
			for _, event := range []struct {
				name string
				run  func()
			}{
				{"start", func() { tt.Compose("b", 1) }},
				{"update", func() { tt.Compose("bianji", 6) }},
				{"commit", func() { tt.Type("编辑") }},
				{"restart", func() { tt.Compose("n", 1) }},
				{"cancel", func() { tt.Compose("", 0) }},
			} {
				step = event.name
				event.run()
				checkFrame()
				if got := p.state.ScrollY(); got != scroll {
					t.Fatalf("%s: scroll moved from %g to %g", step, scroll, got)
				}
			}
			if got := p.state.Buffer.String(); got != note[:at]+"编辑"+note[at:] {
				t.Fatal("expected committed text followed by cancellation")
			}
		})
	}
}

func TestCompositionForkKeepsUTF16AndSavedLineEndings(t *testing.T) {
	const prefix = "开头\r\n"
	const tail = "\r结尾\n"
	app, tt := writingTest(t, prefix+"😀字"+tail)
	in := app.page.inputMethod
	start := ui.UTF16Len("开头\n")
	// The first UTF-16 offset splits the emoji surrogate pair.
	r := ui.TextInputRange{Start: start + 1, End: start + 2}
	if text, actual := in.TextForRange(r); text != "😀" || actual.Start != start || actual.End != start+2 {
		t.Fatalf("surrogate range %v returned %q at %v", r, text, actual)
	}
	in.SetTextSelection(ui.TextInputRange{Start: start, End: start + 2})
	tt.Frame()
	tt.Compose("ni", 2)
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, err := app.files.Read("A.md"); err != nil || got != prefix+"😀字"+tail {
		t.Fatalf("preedit changed saved note to %q (%v)", got, err)
	}
	tt.Type("你")
	if err := app.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, err := app.files.Read("A.md"); err != nil || got != prefix+"你字"+tail {
		t.Fatalf("commit or line endings changed to %q (%v)", got, err)
	}
}
