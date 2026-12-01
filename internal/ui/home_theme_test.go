package ui

import (
	"image/color"
	"math"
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
		pixels := tt.Image()
		x, y := int(r.X+4), int(r.Y+r.H/2)
		got := pixels.RGBAAt(x, y)
		if app.palette == theme.Paper && (label == "A.md" || label == "New note" && app.list) {
			base := app.Scheme().UI.Background
			wash, alpha := ui.RGB(255, 254, 250), 0.46
			if app.dark {
				wash, alpha = ui.RGB(255, 253, 248), 0.075
			}
			expected := base.Mix(wash, float32(alpha))
			varied := false
			for dy := -6; dy <= 6; dy++ {
				pixel := pixels.RGBAAt(x, y+dy)
				varied = varied || pixel != got
				limit := math.Ceil(11*(1-alpha)) + 1
				for _, diff := range []int{int(pixel.R) - int(expected.R), int(pixel.G) - int(expected.G), int(pixel.B) - int(expected.B)} {
					if math.Abs(float64(diff)) > limit {
						t.Fatalf("%s: paper wash %v outside grain range around %v", label, pixel, expected)
					}
				}
			}
			if !varied {
				t.Fatalf("%s: missing paper grain", label)
			}
			return
		}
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
			} else if palette == theme.Classic {
				s.UI = theme.ClassicLibraryLight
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
				edge := func() color.RGBA { return tt.Image().RGBAAt(int(r.X+r.W/2), int(r.Y+1)) }
				tt.Move(x, y)
				hover := edge()
				face("A.md", s.UI.Surface)
				tt.Press(x, y)
				face("A.md", s.UI.Surface)
				if edge() == hover {
					t.Fatalf("%s %s: pressed edge matches hover", palette.Name, view)
				}
				if pressed, _ := tt.Find("A.md"); pressed != r {
					t.Fatal("interaction moved the note")
				}
				tt.Move(1, 1)
				tt.Release(1, 1)
			}
		}
	}
}

func TestLibraryNoteKeyboardAndTouch(t *testing.T) {
	for _, view := range []string{"Cards", "List"} {
		app, tt := writingTest(t, "# A note")
		app.layout.touch = true
		tt.SetSize(744, 1133)
		if err := tt.Click("Back to library"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(view); err != nil {
			t.Fatal(err)
		}
		for steps := 0; steps < 30 && !tt.Focused("A.md"); steps++ {
			tt.Key(0, ui.KeyTab)
		}
		if !tt.Focused("A.md") {
			t.Fatalf("%s: Tab did not reach note", view)
		}
		tt.Key(0, ui.KeyEnter)
		if app.home {
			t.Fatalf("%s: Enter did not open note", view)
		}
		if err := tt.Click("Back to library"); err != nil {
			t.Fatal(err)
		}
		r, _ := tt.Find("A.md")
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.TouchDown(1, x, y)
		tt.Press(x, y)
		tt.TouchUp(1, x, y)
		tt.Release(x, y)
		if app.home {
			t.Fatalf("%s: tap did not open note", view)
		}
	}
}
