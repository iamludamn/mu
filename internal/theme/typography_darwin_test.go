package theme

import (
	"bytes"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBodyStrongCoreTextWeight(t *testing.T) {
	if err := PrepareFonts(); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		text                      string
		regular, strong           string
		regularWeight, boldWeight int
		italic                    bool
	}{
		{"OS", "Inter-Regular.otf", "Inter-SemiBold.otf", 400, 600, false},
		{"构建频率", "SourceHanSansCN-Regular.otf", "SourceHanSansCN-Medium.otf", 400, 500, false},
		{"Ag", "Inter-Italic.otf", "Inter-SemiBoldItalic.otf", 400, 600, true},
	} {
		t.Run(sample.text, func(t *testing.T) {
			regular := renderFont(sample.text, ProseFont, BodySize, 400, sample.italic)
			strong := renderFont(sample.text, ProseFont, BodySize, 700, sample.italic)
			for _, face := range []struct {
				file   string
				weight int
				pixels []byte
			}{
				{sample.regular, sample.regularWeight, regular},
				{sample.strong, sample.boldWeight, strong},
			} {
				data, err := fontFiles.ReadFile("fonts/" + face.file)
				if err != nil {
					t.Fatal(err)
				}
				alias := "Reference " + face.file
				if err := ui.RegisterFont(data, alias); err != nil {
					t.Fatal(err)
				}
				if want := renderFont(sample.text, alias, BodySize, face.weight, sample.italic); !bytes.Equal(face.pixels, want) {
					t.Errorf("prose differs from the original %s raster", face.file)
				}
			}
			r, b := fontInk(regular), fontInk(strong)
			system := fontInk(renderFont(sample.text, UIFont, BodySize, 700, sample.italic))
			t.Logf("ink regular=%d strong=%d system bold=%d", r, b, system)
			if r == 0 || b <= r {
				t.Fatalf("strong should have more ink than regular")
			}
			if !sample.italic {
				ratio := float64(b) / float64(r)
				if ratio < 1.15 || ratio > 1.45 {
					t.Errorf("strong/regular ink ratio %.2f outside [1.15, 1.45]", ratio)
				}
				if sample.text != "OS" && b >= system {
					t.Error("Han strong should have less ink than system bold")
				}
				for i, size := range HeadingSize[:3] {
					heading := fontInk(renderFont(sample.text, ProseFont, size, 700, false))
					if heading <= b {
						t.Errorf("H%d ink %d should exceed body strong ink %d", i+1, heading, b)
					}
				}
			}
			base := ui.Font{Family: ProseFont, Size: BodySize, Weight: 400, Italic: sample.italic}
			bold := base
			bold.Weight = 700
			if base.Metrics() != bold.Metrics() {
				t.Errorf("strong changes line metrics from %+v to %+v", base.Metrics(), bold.Metrics())
			}
			regularGlyphs := ui.Shape(sample.text, base)
			strongGlyphs := ui.Shape(sample.text, bold)
			var regularWidth, strongWidth float32
			if len(regularGlyphs) != len(strongGlyphs) {
				t.Fatal("regular and strong shaped different glyph counts")
			}
			for i, glyph := range regularGlyphs {
				regularWidth += glyph.Advance
				strongWidth += strongGlyphs[i].Advance
			}
			t.Logf("advances regular=%.3f strong=%.3f", regularWidth, strongWidth)
			if sample.text == "构建频率" && regularWidth != strongWidth {
				t.Error("Han strong changed the text advance")
			}
		})
	}
}

func renderFont(sample, family string, size float32, weight int, italic bool) []byte {
	view := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.Hex("#FFFFFF")).AlignItems(ui.Start).Children(func() {
			label := ui.Text(c, sample).Font(family).FontSize(size).FontWeight(weight).TextColor(ui.Hex("#000000"))
			if italic {
				label.Italic()
			}
		})
	}, 180, 64)
	return view.Image().Pix
}

func fontInk(pixels []byte) int {
	ink := 0
	for i := 0; i < len(pixels); i += 4 {
		ink += 255 - int(pixels[i])
	}
	return ink
}
