package theme

import (
	"bytes"
	"image"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProseRendersWithSystemAndBundledFallbacks(t *testing.T) {
	if err := PrepareFonts(); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct{ text, family string }{
		{"Ag", ProseFont},
		{"\u6c34\u4f4d", ProseFont}, // "water level" in Simplified Chinese
		{"\u6c38\u95e8\u9aa8\u76f4", "Source Han Serif CN"},
	} {
		regular := glyphMask(sample.text, sample.family, 400, false)
		bold := glyphMask(sample.text, sample.family, 700, false)
		if len(regular) == 0 || len(bold) == 0 || bytes.Equal(regular, bold) {
			t.Fatalf("%q lacks distinct regular and bold glyphs in %s", sample.text, sample.family)
		}
	}
	regular := glyphMask("Ag", ProseFont, 400, false)
	italic := glyphMask("Ag", ProseFont, 400, true)
	if len(italic) == 0 || bytes.Equal(italic, regular) {
		t.Fatal("Latin prose lacks distinct italic glyphs")
	}
}

func TestDefaultFontStacks(t *testing.T) {
	for _, stack := range []struct{ name, family string }{
		{"prose", ProseFont}, {"UI", UIFont}, {"table", TableFont}, {"code", Mono},
	} {
		t.Run(stack.name, func(t *testing.T) {
			weights := []int{400}
			if runtime.GOOS == "darwin" {
				weights = []int{400, 600, 700}
			}
			for _, sample := range []struct{ text, alternate string }{
				{"Ag", "Wy"},
				{"构建频率", "水位变化"},
			} {
				var masks [][]byte
				for _, weight := range weights {
					mask := glyphMask(sample.text, stack.family, weight, false)
					if len(mask) == 0 || bytes.Equal(mask, glyphMask(sample.alternate, stack.family, weight, false)) {
						t.Fatalf("%q lacks readable glyphs at weight %d", sample.text, weight)
					}
					for _, previous := range masks {
						if bytes.Equal(previous, mask) {
							t.Fatalf("%q has identical glyphs at weight %d and a lighter weight", sample.text, weight)
						}
					}
					masks = append(masks, mask)
				}
			}
		})
	}
	for _, weight := range []int{400, 600, 700} {
		glyphs := ui.Shape("iM", ui.Font{Family: Mono, Size: CodeSize, Weight: weight})
		if len(glyphs) != 2 || glyphs[0].Advance != glyphs[1].Advance {
			t.Errorf("code face is not monospaced at weight %d: %v", weight, glyphs)
		}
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
