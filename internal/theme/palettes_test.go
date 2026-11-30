package theme

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSlateAndStoneTextContrast(t *testing.T) {
	for _, p := range []*Palette{Slate, Stone} {
		for _, s := range []Scheme{p.Light, p.Dark} {
			check := func(ink, surface ui.Color) {
				t.Helper()
				a, b := luminance(ink), luminance(surface)
				if ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05); ratio < 4.5 {
					t.Errorf("%s text %v on %v has %.2f:1 contrast", p.Name, ink, surface, ratio)
				}
			}
			for _, bg := range []ui.Color{s.UI.Background, s.UI.Surface, s.UI.SurfaceHover} {
				check(s.UI.Text, bg)
				check(s.UI.TextMuted, bg)
				check(s.UI.Focus, bg)
			}
			for _, bg := range []ui.Color{s.UI.Accent, s.UI.AccentHover, s.UI.AccentPressed} {
				check(s.UI.AccentText, bg)
			}
		}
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
