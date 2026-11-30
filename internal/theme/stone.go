package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var Stone = &Palette{Name: "Stone", Light: stoneScheme(false), Dark: stoneScheme(true)}

func stoneScheme(dark bool) Scheme {
	s50, s100 := ui.Hex("#FBF6ED"), ui.Hex("#EFEBE2")
	s200, s300 := ui.Hex("#DAD6CD"), ui.Hex("#C1BDB5")
	s400, s600 := ui.Hex("#A5A199"), ui.Hex("#6F6B63")
	s700, s800, s900 := ui.Hex("#56524B"), ui.Hex("#3D3A33"), ui.Hex("#27241D")

	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover, t.Border = s200, s100, s300, s400
	t.Text, t.TextMuted, t.Focus, t.Scrollbar = s900, s800, s900, s600
	t.AccentHover, t.AccentPressed = s800, s700
	kind, call, value := s800, s700, s800
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface, t.SurfaceHover, t.Border = s900, s800, s700, s600
		t.Text, t.TextMuted, t.Focus, t.Scrollbar = s50, s200, s100, s400
		t.AccentHover, t.AccentPressed = s100, s200
		kind, call, value = s100, s200, s100
	}
	t.Accent, t.AccentText = t.Text, t.Background
	t.Inverse, t.InverseText = t.Text, t.Background
	t.SurfacePressed = t.SurfaceHover
	s := finishScheme(t, t.Text, kind, call, value)
	s.Editor.LineNumber = t.TextMuted
	s.Editor.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: t.Text, Bold: true}
	return s
}
