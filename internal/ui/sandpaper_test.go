package ui

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func sandpaperPixel(c color.RGBA, base ui.Color) bool {
	dr, dg, db := int(c.R)-int(base.R), int(c.G)-int(base.G), int(c.B)-int(base.B)
	return c.A == 255 && dr == dg && dg == db && dr >= -11 && dr <= 11
}

func TestSandpaperOnLibraryAndTable(t *testing.T) {
	const note = "# Observations\n\n| Time | Recorded |\n| --- | --- |\n| 04:12 | Sunrise |\n"
	a, tt := writingTest(t, note)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	check := func(area image.Rectangle) {
		t.Helper()
		pixels := tt.Image()
		base := a.Scheme().UI.Background
		colors := map[color.RGBA]bool{}
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				c := pixels.RGBAAt(x, y)
				if !sandpaperPixel(c, base) {
					t.Fatalf("unexpected paper color %v at %d,%d", c, x, y)
				}
				colors[c] = true
			}
		}
		if len(colors) < 3 {
			t.Fatalf("%d paper colors", len(colors))
		}
	}
	for _, dark := range []bool{false, true} {
		click("Back to library")
		if dark {
			click("Switch to dark mode")
		}
		check(image.Rect(75, 650, 135, 700))
		click("A.md")
		cell, ok := tt.Find("Sunrise")
		if !ok {
			t.Fatal("missing table cell")
		}
		x, y := int(cell.X+cell.W/2), int(cell.Y+3)
		check(image.Rect(x, y, x+35, y+4))
		restored, err := New(a.files, nil, a.Session())
		if err != nil || restored.Scheme() != a.Scheme() {
			t.Fatal("Paper was not restored", err)
		}
	}
	if err := a.Flush(); err != nil {
		t.Fatal(err)
	}
	if s, err := a.files.Read("A.md"); s != note || err != nil {
		t.Fatal("appearance changed note", err)
	}
}

func TestPaperGrainShowsThroughQuote(t *testing.T) {
	a, tt := writingTest(t, "> 河岸\n\n正文")
	for _, dark := range []bool{false, true} {
		a.setAppearance(theme.Paper, dark)
		tt.Frame()
		body, ok := tt.Find("Note body")
		if !ok {
			t.Fatal("missing editor")
		}
		pixels := tt.Image()
		y := int(body.Y + float32((a.page.state.LineTop(0)+a.page.state.LineTop(1))/2))
		tints := map[color.RGBA]bool{}
		for x := int(body.X) + 16; x < int(body.X)+56; x++ {
			c := pixels.RGBAAt(x, y)
			// The same tile position one repeat below is bare paper.
			if c == pixels.RGBAAt(x, y+theme.PaperTileSize) {
				t.Fatalf("unshaded quote at %d,%d, dark=%t", x, y, dark)
			}
			tints[c] = true
		}
		if len(tints) < 3 {
			t.Fatalf("expected visible paper grain inside quote, got %d colors, dark=%t", len(tints), dark)
		}
	}
}
