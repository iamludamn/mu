package theme

import (
	"bytes"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProseUsesSerifGlyphs(t *testing.T) {
	if err := PrepareFonts(); err != nil {
		t.Fatal(err)
	}
	available := make(map[string]bool)
	for _, f := range ui.FontFamilies() {
		available[f.Name] = true
	}
	for _, sample := range []struct{ text, families string }{
		{"Ag", "Charter, Georgia, Noto Serif, Liberation Serif, Noto Serif SC"},
		{"永门骨直", "Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, Noto Serif SC"},
	} {
		var family string
		for _, f := range strings.Split(sample.families, ", ") {
			if available[f] {
				family = f
				break
			}
		}
		if family == "" {
			t.Fatalf("missing serif for %q", sample.text)
		}
		for _, weight := range []int{400, 700} {
			got := glyphMask(sample.text, ProseFont, weight)
			if len(got) == 0 || !bytes.Equal(got, glyphMask(sample.text, family, weight)) || bytes.Equal(got, glyphMask(sample.text, UIFont, weight)) {
				t.Fatalf("%q at %d does not use %s", sample.text, weight, family)
			}
		}
		t.Logf("%s uses %s", sample.text, family)
	}
}

func glyphMask(text, family string, weight int) []byte {
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.Hex("#FFFFFF")).AlignItems(ui.Start).Children(func() {
			ui.Text(c, text).Font(family).FontSize(32).FontWeight(weight).TextColor(ui.Hex("#000000"))
		})
	}, 200, 80)
	img := view.Image()
	var ink image.Rectangle
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if img.RGBAAt(x, y).R < 128 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	var mask []byte
	for y := ink.Min.Y; y < ink.Max.Y; y++ {
		for x := ink.Min.X; x < ink.Max.X; x++ {
			mask = append(mask, img.RGBAAt(x, y).R>>7)
		}
	}
	return mask
}
