package theme

import (
	"bytes"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProseUsesSerifGlyphs(t *testing.T) {
	if err := PrepareFonts(); err != nil {
		t.Fatal(err)
	}
	registered := make(map[string]bool)
	for _, f := range ui.FontFamilies() {
		registered[f.Name] = f.Registered
	}
	for _, sample := range []struct{ text, family string }{
		{"Ag", "Newsreader"},
		{"\u6c38\u95e8\u9aa8\u76f4", "Source Han Serif CN"},
	} {
		family := sample.family
		if !registered[family] {
			t.Fatalf("%s was not registered", family)
		}
		var regular []byte
		for _, weight := range []int{400, 700} {
			got := glyphMask(sample.text, ProseFont, weight, false)
			if len(got) == 0 || !bytes.Equal(got, glyphMask(sample.text, family, weight, false)) || bytes.Equal(got, glyphMask(sample.text, UIFont, weight, false)) {
				t.Fatalf("%q at %d does not use %s", sample.text, weight, family)
			}
			if weight == 400 {
				regular = got
			} else if bytes.Equal(got, regular) {
				t.Fatalf("%s has no distinct bold face", family)
			}
			if family == "Newsreader" {
				italic := glyphMask(sample.text, ProseFont, weight, true)
				if bytes.Equal(italic, got) || !bytes.Equal(italic, glyphMask(sample.text, family, weight, true)) {
					t.Fatalf("missing Newsreader italic at weight %d", weight)
				}
			}
		}
		t.Logf("%s uses %s", sample.text, family)
	}
}

func glyphMask(text, family string, weight int, italic bool) []byte {
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.Hex("#FFFFFF")).AlignItems(ui.Start).Children(func() {
			label := ui.Text(c, text).Font(family).FontSize(32).FontWeight(weight).TextColor(ui.Hex("#000000"))
			if italic {
				label.Italic()
			}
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
