package ui

import (
	"image/color"
	"math"
	"testing"
)

func TestClassicLibraryLayers(t *testing.T) {
	a, tt := writingTest(t, "# Walk")
	a.showHome()
	tt.Frame()
	for _, name := range []string{"List", "Cards"} {
		if _, ok := tt.Find(name); ok {
			t.Fatalf("unexpected library mode control %q", name)
		}
	}
	for _, width := range []int{744, 1200} {
		tt.SetSize(width, 900)
		card, ok := tt.Find("A.md")
		if !ok || math.Abs(float64(card.H-card.W*1.25)) > 0.001 {
			t.Fatal("missing portrait card", card)
		}
		pixels := tt.Image()
		if got := pixels.RGBAAt(2, 300); got != (color.RGBA{241, 241, 241, 255}) {
			t.Fatalf("width %d canvas = %v", width, got)
		}
		if got := pixels.RGBAAt(int(card.X+card.W)-10, int(card.Y+card.H)-5); got != (color.RGBA{255, 255, 255, 255}) {
			t.Fatalf("width %d card = %v", width, got)
		}
	}
}
