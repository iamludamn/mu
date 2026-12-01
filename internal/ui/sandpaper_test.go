package ui

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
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
