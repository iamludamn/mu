package ui

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func TestLibraryPaletteSurfaces(t *testing.T) {
	app, tt := writingTest(t, "# A note\n\nSome text to find.")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	face := func(label string, want ui.Color) {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		// Sample the inset margin, clear of the stroke, text and icons.
		got := tt.Image().RGBAAt(int(r.X+4), int(r.Y+r.H/2))
		if app.palette == theme.Paper && want == app.Scheme().UI.Background && sandpaperPixel(got, want) {
			return
		}
		if got != (color.RGBA{R: want.R, G: want.G, B: want.B, A: want.A}) {
			t.Fatalf("%s (dark=%t, list=%t): %s painted %v, want %v", app.palette.Name, app.dark, app.list, label, got, want)
		}
	}
	click("Back to library")
	for _, dark := range []bool{false, true} {
		if dark {
			click("Switch to dark mode")
		}
		for _, palette := range theme.Palettes {
			click("Color palette")
			if err := tt.ChooseMenuItem(palette.Name); err != nil {
				t.Fatal(err)
			}
			s := palette.Light
			if dark {
				s = palette.Dark
			}
			for _, view := range []string{"Cards", "List"} {
				click(view)
				tt.Move(1, 1)
				face("Note library", s.UI.Background)
				face("Search notes", s.UI.Surface)
				face("Color palette", s.UI.Surface)
				face(view, s.UI.Accent)
				face("A.md", s.UI.Surface)
				if app.list {
					face("New note", s.UI.Surface)
				} else {
					face("New note", s.UI.Background)
				}
				r, _ := tt.Find("A.md")
				x, y := r.X+8, r.Y+r.H/2
				tt.Move(x, y)
				face("A.md", s.UI.SurfaceHover)
				tt.Press(x, y)
				face("A.md", s.UI.SurfacePressed)
				tt.Move(1, 1)
				tt.Release(1, 1)
			}
		}
	}
}
