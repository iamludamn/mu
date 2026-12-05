package theme

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBodyStrongCoreTextWeight(t *testing.T) {
	if err := PrepareFonts(); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []string{"构建频率", "OS"} {
		var coverage []int
		for _, weight := range []int{400, 700} {
			view := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Background(ui.Hex("#FFFFFF")).AlignItems(ui.Start).Children(func() {
					ui.Text(c, sample).Font(ProseFont).FontSize(BodySize).FontWeight(weight).TextColor(ui.Hex("#000000"))
				})
			}, 120, 40)
			img := view.Image()
			ink := 0
			for y := range img.Bounds().Dy() {
				for x := range img.Bounds().Dx() {
					ink += 255 - int(img.RGBAAt(x, y).R)
				}
			}
			coverage = append(coverage, ink)
		}
		t.Logf("%q ink coverage at weights 400 and 700: %v", sample, coverage)
		if coverage[0] == 0 || coverage[1] <= coverage[0] {
			t.Errorf("%q should render with distinctly heavier ink at weight 700", sample)
		}
	}
}
