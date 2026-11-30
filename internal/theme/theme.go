package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	LightBackground = "#FFFFFF"
	DarkBackground  = "#111113"
	Measure         = 700
	BodySize        = 16
	Leading         = 1.75
	CodeSize        = 13
	CodeLeading     = 21.0 / CodeSize
	Radius          = 6
	UIFont          = "system-ui, Inter, PingFang SC, Microsoft YaHei, Noto Sans CJK SC, sans-serif"
	ProseFont       = "Charter, Georgia, Noto Serif, Liberation Serif, Songti SC, STSong, Noto Serif CJK SC, Source Han Serif SC, Noto Serif SC, serif"
	Mono            = "monospace, Noto Sans Mono CJK SC, PingFang SC"
)

var HeadingSize = [...]float32{26, 22, 19, 17, 16, 15}
var HeadingHeight = [...]float32{36, 31, 27, 24, 23, 22}

var (
	Blue  = ui.Hex("#1D4ED8")
	Light = appearance(false)
	Dark  = appearance(true)
)

type Scheme struct {
	UI     *ui.Theme
	Editor *editor.Theme
}

func appearance(dark bool) Scheme {
	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover = ui.Hex(LightBackground), ui.Hex("#FAFAFA"), ui.Hex("#F4F4F5")
	t.Text, t.TextMuted, t.Border = ui.Hex("#09090B"), ui.Hex("#52525B"), ui.Hex("#D4D4D8")
	t.Accent, t.AccentText = ui.Hex("#18181B"), ui.Hex("#FFFFFF")
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface, t.SurfaceHover = ui.Hex(DarkBackground), ui.Hex("#18181B"), ui.Hex("#27272A")
		t.Text, t.TextMuted, t.Border = ui.Hex("#E4E4E7"), ui.Hex("#A1A1AA"), ui.Hex("#27272A")
		t.Accent, t.AccentText = ui.Hex("#FAFAFA"), ui.Hex("#09090B")
	}
	t.Font = UIFont
	t.FontSize, t.Radius = 13, Radius
	t.SurfacePressed, t.AccentHover, t.AccentPressed = t.SurfaceHover, t.Accent, t.Accent
	t.InactiveAccent, t.Focus, t.FocusRingWidth = t.Accent, Blue, 1
	if dark {
		t.Focus = ui.Hex("#8AB4FF")
	}
	t.Selection = t.Focus.Alpha(0.20)

	e := editor.DefaultTheme(t)
	for k := range e.Tokens {
		e.Tokens[k] = editor.TokenStyle{Color: t.Text}
	}
	keyword, kind, call, value := ui.Hex("#6D28D9"), ui.Hex("#0369A1"), ui.Hex("#0F766E"), ui.Hex("#9A3412")
	if dark {
		keyword, kind, call, value = ui.Hex("#CDA6FC"), ui.Hex("#7BCCF0"), ui.Hex("#72CFC7"), ui.Hex("#EDB775")
	}
	for token, color := range map[editor.TokenKind]ui.Color{
		editor.TokenKeyword: keyword, editor.TokenType: kind, editor.TokenFunction: call,
		editor.TokenString: call, editor.TokenNumber: call, editor.TokenConstant: kind, editor.TokenVariable: value,
	} {
		e.Tokens[token] = editor.TokenStyle{Color: color}
	}
	e.Tokens[editor.TokenPunctuation] = editor.TokenStyle{Color: t.TextMuted}
	e.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: t.Text, Bold: true}
	e.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: t.Text, Italic: true}
	e.Tokens[editor.TokenLink] = editor.TokenStyle{Color: t.Focus}
	e.Tokens[editor.TokenComment] = editor.TokenStyle{Color: t.TextMuted, Italic: true}
	e.Tokens[editor.TokenDeleted] = editor.TokenStyle{Color: t.Text}
	e.Cursor = t.Focus
	e.Match, e.CurrentMatch = Blue.Alpha(0.12), Blue.Alpha(0.22)
	e.Occurrence, e.MatchingBracket = ui.Color{}, ui.Color{}
	return Scheme{UI: t, Editor: e}
}
