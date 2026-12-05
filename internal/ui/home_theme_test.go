package ui

import (
	"image/color"
	"testing"
)

func TestClassicLibraryLayers(t *testing.T) {
	a, tt := writingTest(t, "# Walk")
	a.showHome()
	tt.Frame()
	for _, view := range []string{"Cards", "List"} {
		if err := tt.Click(view); err != nil {
			t.Fatal(err)
		}
		card, ok := tt.Find("A.md")
		if !ok {
			t.Fatal("missing library note")
		}
		pixels := tt.Image()
		if got := pixels.RGBAAt(2, 300); got != (color.RGBA{238, 238, 239, 255}) {
			t.Fatalf("%s canvas = %v", view, got)
		}
		if got := pixels.RGBAAt(int(card.X+card.W)-10, int(card.Y+card.H)-5); got != (color.RGBA{255, 255, 255, 255}) {
			t.Fatalf("%s card = %v", view, got)
		}
	}
}
