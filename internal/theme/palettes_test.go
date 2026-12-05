package theme

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestSlateAndStoneTextContrast(t *testing.T) {
	for _, p := range []*Palette{Slate, Stone} {
		for _, s := range []Scheme{p.Light, p.Dark} {
			for _, bg := range []ui.Color{s.UI.Background, s.UI.Surface, s.UI.SurfaceHover} {
				checkContrast(t, p.Name, s.UI.Text, bg)
				checkContrast(t, p.Name, s.UI.TextMuted, bg)
				checkContrast(t, p.Name, s.UI.Focus, bg)
			}
			for _, bg := range []ui.Color{s.UI.Accent, s.UI.AccentHover, s.UI.AccentPressed} {
				checkContrast(t, p.Name, s.UI.AccentText, bg)
			}
		}
	}
}

func TestClassicLightTextContrast(t *testing.T) {
	s := Classic.Light
	for _, bg := range []ui.Color{s.UI.Background, s.UI.Surface, s.UI.SurfaceHover} {
		checkContrast(t, "Classic light", s.UI.Text, bg)
		checkContrast(t, "Classic light", s.UI.TextMuted, bg)
		checkContrast(t, "Classic light", s.UI.Focus, bg)
	}
	checkContrast(t, "Classic light accent", s.UI.AccentText, s.UI.Accent)
	for _, style := range s.Editor.Tokens {
		checkContrast(t, "Classic light editor", style.Color, s.UI.Background)
	}
	library := ClassicLibraryLight
	for _, bg := range []ui.Color{library.Background, library.Surface, library.SurfaceHover, library.SurfacePressed} {
		checkContrast(t, "Classic light library", library.TextMuted, bg)
	}
}

func checkContrast(t *testing.T, name string, ink, surface ui.Color) {
	t.Helper()
	a, b := luminance(ink), luminance(surface)
	if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
		t.Errorf("%s text %v on %v has %.2f:1 contrast", name, ink, surface, ratio)
	}
}

func luminance(c ui.Color) float64 {
	linear := func(channel uint8) float64 {
		v := float64(channel) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func TestProseHierarchyAndInk(t *testing.T) {
	if BodySize != 15.5 || HeadingSize[2]-BodySize < 3 {
		t.Fatalf("body %g and H3 %g are too close", float32(BodySize), HeadingSize[2])
	}
	for i := 1; i < len(HeadingSize); i++ {
		if HeadingSize[i] >= HeadingSize[i-1] {
			t.Fatalf("heading sizes do not decrease: %v", HeadingSize)
		}
	}
	for _, p := range []*Palette{Classic, Stone, Slate} {
		for _, s := range []Scheme{p.Light, p.Dark} {
			ink := s.UI.Text
			if s.Editor.Text == ink || s.Editor.Tokens[editor.TokenText].Color != s.Editor.Text ||
				s.Editor.Tokens[editor.TokenHeading].Color != ink || s.Editor.Tokens[editor.TokenStrong].Color != ink {
				t.Errorf("%s: expected softened prose and full-ink headings and strong text", p.Name)
			}
			a, b := luminance(s.Editor.Text), luminance(s.UI.Background)
			if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
				t.Errorf("%s: prose has %.2f:1 contrast on its canvas", p.Name, ratio)
			}
		}
	}
}
