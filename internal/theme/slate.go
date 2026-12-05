package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

var Slate = &Palette{Name: "Slate", Light: slateScheme(false), Dark: slateScheme(true)}

func slateScheme(dark bool) Scheme {
	s50, s100 := ui.Hex("#F3F7FE"), ui.Hex("#E7EBF3")
	s200, s400 := ui.Hex("#D3D8E0"), ui.Hex("#9DA2A9")
	s600, s700 := ui.Hex("#6B6F76"), ui.Hex("#4F5359")
	s800, s900 := ui.Hex("#373B41"), ui.Hex("#21242A")

	// Both canvases need light native window controls and status bar text.
	t := ui.DarkTheme()
	t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = s600, s600.Mix(s700, 0.4), s700, s800
	t.Border, t.Scrollbar = s400, s200
	t.Text, t.TextMuted, t.Focus = ui.Hex("#FFFFFF"), s50, s50
	kind, call, value := s50, t.Text, s50
	selection := s900
	if dark {
		t.Background, t.Surface, t.SurfaceHover, t.SurfacePressed = s900, s800, s700, s800
		t.Border, t.Scrollbar = s600, s400
		t.Text, t.TextMuted, t.Focus = s50, s200, s100
		kind, call, value = s100, s200, s50
		selection = s700
	}
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = t.Text, s100, s200, s900
	t.Inverse, t.InverseText = s50, s900

	s := finishScheme(t, t.Text, kind, call, value)
	if !dark {
		// Keep at least 4.5:1 prose contrast on the light Slate canvas.
		s.Editor.Text = t.Background.Mix(t.Text, 0.93)
		s.Editor.Tokens[editor.TokenText].Color = s.Editor.Text
	}
	t.Selection = selection
	s.Editor.Selection, s.Editor.InactiveSelection = selection, selection.Alpha(0.65)
	s.Editor.Match, s.Editor.CurrentMatch = selection.Alpha(0.65), selection
	s.Editor.ActiveLine = selection.Alpha(0.12)
	s.Editor.LineNumber = t.TextMuted
	s.Editor.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: t.Text, Bold: true}
	return s
}
