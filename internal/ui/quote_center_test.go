package ui

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

// Measure ink in the rendered editor independently of its text-input geometry.
// The Classic light palette keeps the background and the glyphs distinct.
func checkQuoteInk(t *testing.T, im *image.RGBA, body ui.Rect, top, bottom float64) image.Rectangle {
	t.Helper()
	band := image.Rect(int(body.X)+8, int(body.Y)+int(math.Ceil(top)), int(body.X+body.W), int(body.Y)+int(bottom))
	var ink image.Rectangle
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			if px := im.RGBAAt(x, y); px.A > 200 && px.R < 120 && px.G < 120 && px.B < 120 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if ink.Empty() {
		t.Fatalf("no glyphs in quote row %v", band)
	}
	delta := (ink.Min.X + ink.Max.X) - (band.Min.X + band.Max.X)
	if abs := math.Abs(float64(delta) / 2); abs > 5 {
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
	for line := 0; line < 2; line++ {
		checkQuoteInk(t, im, body, lineTop(line), lineTop(line+1))
	}

	center := (8 + body.W) / 2
	y := float32((lineTop(1) + lineTop(2)) / 2)
	tt.ClickAt(body.X+center, body.Y+y)
	caret := len(first + "\n> 河水")
	if got := p.state.Cursor(); got != caret {
		t.Errorf("click at the center placed caret at byte %d, want %d", got, caret)
	}
	cr, _, ok := p.inputMethod.BoundsForRange(p.inputMethod.units(caret, caret))
	if !ok || math.Abs(float64(cr.X-center)) > 5 {
		t.Errorf("native text input caret at %v (available %v), want x %.1f", cr, ok, center)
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
		top := p.state.LineTop
		rowHeight := top(1) - top(0)
		if top(2)-top(1) < 1.9*rowHeight {
			t.Fatal("long quote did not wrap")
		}
		im := tt.Image()
		last := checkQuoteInk(t, im, body, top(2)-rowHeight, top(2))
		if last.Dx() > int(body.W*0.8) {
			t.Fatal("fixture needs a distinctly shorter last row")
		}
	}
}
