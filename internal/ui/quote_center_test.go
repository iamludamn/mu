package ui

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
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
	a.setAppearance(theme.Classic, false)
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
		a.setAppearance(theme.Classic, false)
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
