package ui

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/theme"
)

func darkInk(im *image.RGBA, band image.Rectangle) image.Rectangle {
	var ink image.Rectangle
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			if px := im.RGBAAt(x, y); px.A > 200 && px.R < 120 && px.G < 120 && px.B < 120 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

// Measure ink in the rendered editor independently of its text-input geometry.
// The Classic light palette keeps the background and the glyphs distinct.
func checkQuoteInk(t *testing.T, im *image.RGBA, body ui.Rect, top, bottom, tolerance float64) image.Rectangle {
	t.Helper()
	band := image.Rect(int(body.X)+readingColumnLeft, int(body.Y)+int(math.Ceil(top)), int(body.X)+readingColumnLeft+int(readingColumnWidth(body.W)), int(body.Y)+int(bottom))
	ink := darkInk(im, band)
	if ink.Empty() {
		t.Fatalf("no glyphs in quote row %v", band)
	}
	delta := (ink.Min.X + ink.Max.X) - (band.Min.X + band.Max.X)
	// Centering uses whole monospace spaces. Ink bearings and pixel
	// rounding can add another point at the smaller prose size.
	if abs := math.Abs(float64(delta) / 2); abs > tolerance {
		t.Errorf("glyphs at %v are %.1f points from the center of %v", ink, abs, band)
	}
	return ink
}

func TestCenteredQuoteTypingAndClick(t *testing.T) {
	const first = "> 靠近河面可以听见水声"
	const rest = "\n\n正文"
	a, tt := writingTest(t, first+rest)
	p := a.page
	p.state.Select(len(first), len(first))
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("河水岸风")
	const want = first + "\n> 河水岸风" + rest
	p.state.Select(len(want), len(want))
	tt.Frame()
	body, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("missing editor")
	}
	lineTop := p.state.LineTop
	im := tt.Image()
	var centerY [2]float32
	for line := range centerY {
		ink := checkQuoteInk(t, im, body, lineTop(line), lineTop(line+1), 6)
		centerY[line] = float32(ink.Min.Y+ink.Max.Y)/2 - body.Y
	}
	firstCaret := p.inputMethod.units(len("> 靠近"), len("> 靠近"))
	firstRect, _, ok := p.inputMethod.BoundsForRange(firstCaret)
	if !ok || math.Abs(float64(firstRect.Y+firstRect.H/2-centerY[0])) > 4 {
		t.Errorf("first quote's native caret at %v (available %v), glyph center y %.1f", firstRect, ok, centerY[0])
	}

	center := readingColumnLeft + readingColumnWidth(body.W)/2
	y := centerY[1]
	tt.ClickAt(body.X+center, body.Y+y)
	caret := len(first + "\n> 河水")
	if got := p.state.Cursor(); got != caret {
		t.Errorf("click at the center placed caret at byte %d, want %d", got, caret)
	}
	cr, _, ok := p.inputMethod.BoundsForRange(p.inputMethod.units(caret, caret))
	if !ok || math.Abs(float64(cr.X-center)) > 5 || math.Abs(float64(cr.Y+cr.H/2-y)) > 4 {
		t.Errorf("native text input caret at %v (available %v), expected near (%.1f, %.1f)", cr, ok, center, y)
	}
	index, ok := p.inputMethod.IndexForPoint(ui.Point{X: center, Y: y})
	if wantIndex := ui.UTF16Len(first + "\n> 河水"); !ok || index != wantIndex {
		t.Errorf("native text hit at the center = %d, want UTF-16 index %d", index, wantIndex)
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, err := a.files.Read("A.md"); err != nil || got != want {
		t.Fatalf("saved quote %q, want %q, error %v", got, want, err)
	}
}

func TestCenteredQuoteSoftWrap(t *testing.T) {
	for _, tc := range []struct {
		width int
		text  string
	}{{440, strings.Repeat("河", 35)}, {410, strings.Repeat("House of the rising sun. Water from the riverbed is lost. 靠近河面。 ", 3)}} {
		src := "> 江岸\n> " + tc.text + "\n\n正文"
		a, tt := writingTest(t, src)
		p := a.page
		p.state.Select(len(src), len(src))
		tt.SetSize(tc.width, 740)
		tt.Frame()
		body, ok := tt.Find("Note body")
		if !ok {
			t.Fatal("missing editor")
		}
		layout, _ := p.inputMethod.lineGeometry(1)
		rows := layout.Lines()
		if len(rows) < 2 {
			t.Fatal("long quote did not wrap")
		}
		row := rows[len(rows)-1].Rect
		y := p.state.LineTop(1) + float64(row.Y)
		tolerance := 6.0
		if strings.HasSuffix(strings.TrimSpace(tc.text), "。") {
			// The full-width stop leaves blank space on the right of its ink.
			tolerance += theme.CodeSize / 4
		}
		last := checkQuoteInk(t, tt.Image(), body, y, y+float64(row.H), tolerance)
		if last.Dx() > int(body.W*0.8) {
			t.Fatal("fixture needs a distinctly shorter last row")
		}
	}
}

func TestCenteredQuoteWrappedPreeditUnderline(t *testing.T) {
	// Fill row 1 of a centered quote so IME preedit wraps onto centered row 2
	// right at the wrap boundary (pad.Offset == marked start).
	a, tt := writingTest(t, "> 构\n\n正文")
	tt.SetSize(780, 500)
	p := a.page
	in := p.inputMethod
	// Grow row 1 until one more CJK character would wrap, then compose "jian"
	// so "jian" wraps onto centered row 2 right at pad.Offset == marked start.
	quote := "> "
	for range 80 {
		next := quote + "构"
		p.state.Buffer.Edit(editor.Edit{Start: 0, End: p.state.Buffer.Len(), Text: next + "\n\n正文"})
		p.state.Select(len(next), len(next))
		tt.Frame()
		if len(in.quotePads[0]) > 1 {
			break
		}
		quote = next
	}
	p.state.Buffer.Edit(editor.Edit{Start: 0, End: p.state.Buffer.Len(), Text: quote + "\n\n正文"})
	p.state.Select(len(quote), len(quote))
	tt.Frame()
	if len(in.quotePads[0]) != 1 {
		t.Fatalf("expected 1-row quote before preedit, got %d pads", len(in.quotePads[0]))
	}
	body, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("missing editor")
	}
	before := tt.Image()
	in.SetMarkedText(nil, "jian", ui.TextInputRange{Start: 4, End: 4})
	tt.Frame()
	if in.marked == nil {
		t.Fatal("missing marked text")
	}
	start, end := in.bytes(*in.marked)
	if len(in.quotePads[0]) < 2 {
		t.Fatalf("expected wrapped quote with at least 2 centering pads, got %d", len(in.quotePads[0]))
	}
	if got := in.quotePads[0][1].Offset; got != start {
		t.Fatalf("expected row 2 pad at marked start %d, got %d", start, got)
	}
	rects := in.lineSelectionRects(0, start, end)
	if len(rects) != 1 {
		t.Fatalf("wrapped preedit produced %d rects %+v, want 1 rect on row 2 only", len(rects), rects)
	}
	rect := rects[0]
	colW := readingColumnWidth(body.W)
	if rect.Y <= 0 {
		t.Fatalf("expected preedit rect on row 2 (Y > 0), got %+v", rect)
	}
	if rect.X < colW*0.25 {
		t.Fatalf("preedit underline started in left centering margin: rect=%+v colW=%.1f", rect, colW)
	}
	if rect.W > 80 {
		t.Fatalf("preedit underline too wide (included centering padding): rect=%+v", rect)
	}

	// Verify rendered pixels: no underline pixels in the left centering margin of row 2,
	// no trailing underline after row 1, and visible underline pixels directly under "jian".
	during := tt.Image()
	row0, _ := p.state.Rect(0)
	lineY := int(body.Y + row0.Y + rect.Y + rect.H*.9)
	marginStart := int(body.X + readingColumnLeft + 4)
	marginEnd := int(body.X + readingColumnLeft + rect.X - 6)
	for x := marginStart; x < marginEnd; x++ {
		for dy := -1; dy <= 1; dy++ {
			px := during.RGBAAt(x, lineY+dy)
			if px.A > 200 && px.R < 150 && px.G < 150 && px.B < 150 {
				t.Fatalf("unexpected dark underline pixel at x=%d (margin [%d,%d), text starts %.1f): %+v", x, marginStart, marginEnd, body.X+readingColumnLeft+rect.X, px)
			}
		}
	}
	underlinePixels := 0
	textStart := int(body.X + readingColumnLeft + rect.X + 1)
	textEnd := int(body.X + readingColumnLeft + rect.X + rect.W - 1)
	for x := textStart; x < textEnd; x++ {
		for dy := -1; dy <= 1; dy++ {
			if before.RGBAAt(x, lineY+dy) != during.RGBAAt(x, lineY+dy) {
				underlinePixels++
				break
			}
		}
	}
	if underlinePixels < max(4, (textEnd-textStart)/2) {
		t.Fatalf("expected underline pixels under preedit text [%d,%d), got %d", textStart, textEnd, underlinePixels)
	}
}

func TestCenteredQuoteMarksSkipPadding(t *testing.T) {
	// Mark starting at row 1 start and crossing onto centered row 2 must never underline padding.
	const inner = "河面水声靠近岸边风起云涌持续延伸到第二行居中"
	const src = "> <u>" + inner + "</u>\n\n正文"
	a, tt := writingTest(t, src)
	tt.SetSize(380, 500)
	p := a.page
	p.state.Select(len(src), len(src))
	tt.Frame()
	body, ok := tt.Find("Note body")
	if !ok {
		t.Fatal("missing editor")
	}
	in := p.inputMethod
	if len(in.quotePads[0]) < 2 {
		t.Fatalf("expected wrapped quote with at least 2 pads, got %d", len(in.quotePads[0]))
	}
	start := strings.Index(src, inner)
	end := start + len(inner)
	rects := in.lineSelectionRects(0, start, end)
	if len(rects) < 2 {
		t.Fatalf("expected mark across wrapped rows, got %+v", rects)
	}
	// Last row is distinctly shorter and centered; its mark rect must not start near x=0.
	last := rects[len(rects)-1]
	colW := readingColumnWidth(body.W)
	if last.X < colW*0.1 {
		t.Fatalf("wrapped mark rect on centered row started in left margin: %+v (colW=%.1f)", last, colW)
	}
	// Row 1 mark must not extend past the right centering margin either.
	first := rects[0]
	if first.X+first.W > colW {
		t.Fatalf("first row mark rect overflowed column width: %+v (colW=%.1f)", first, colW)
	}
}
