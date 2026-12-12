package theme

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	proseLatin  = "Mu Sans"
	proseHan    = "Mu Han"
	Measure     = 560
	BodySize    = 15.5
	Leading     = 28.0 / BodySize
	CodeSize    = 13.5
	CodeLeading = 20.0 / CodeSize
	Radius      = 6
)

var (
	UIFont    = platformFont("system-ui", "system-ui, Inter, Segoe UI, Microsoft YaHei, Noto Sans CJK SC, sans-serif")
	ProseFont = proseLatin + ", " + proseHan + ", system-ui, sans-serif"
	TableFont = ProseFont
	Mono      = platformFont("monospace", "SF Mono, Menlo, Consolas, PingFang SC, Noto Sans Mono CJK SC, monospace")
)

// Apple system fonts let Core Text match the requested weight in its Han cascade.
func platformFont(apple, other string) string {
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		return apple
	}
	return other
}

var HeadingSize = [...]float32{28, 22, 18.5, 16.5, 15.5, 14.5}
var HeadingHeight = [...]float32{36, 32, 28, 24, 24, 20}

type Scheme struct {
	UI     *ui.Theme
	Editor *editor.Theme
}

var (
	Shell    = ui.Hex("#F1F1F1")
	Hairline = ui.Hex("#E3E3E3")
	Classic  = classicScheme()
)

func classicScheme() Scheme {
	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover = ui.Hex("#FFFFFF"), ui.Hex("#F5F5F5"), ui.Hex("#F5F5F5")
	t.SurfacePressed = ui.Hex("#E6E6E6")
	t.Text, t.TextMuted, t.Border = ui.Hex("#1E1E1E"), ui.Hex("#525252"), ui.Hex("#DADADA")
	t.Accent, t.AccentText = ui.Hex("#242424"), t.Background
	t.Focus = t.Accent
	t.AccentHover, t.AccentPressed = t.Accent, t.Accent
	return finishScheme(t, ui.Hex("#642D45"), ui.Hex("#504634"), ui.Hex("#49602F"), ui.Hex("#9A3412"))
}

func finishScheme(t *ui.Theme, keyword, kind, call, value ui.Color) Scheme {
	t.Font, t.FontSize, t.Radius = UIFont, 13, Radius
	t.InactiveAccent, t.FocusRingWidth = t.Accent, 1
	t.Selection = t.Focus.Alpha(0.20)
	e := editor.DefaultTheme(t)
	// Preserve RGB so MyGo treats transparency as explicit and shows the page underneath.
	e.Background.A = 0
	e.Text = t.Background.Mix(t.Text, 0.88)
	for k := range e.Tokens {
		e.Tokens[k] = editor.TokenStyle{Color: t.Text}
	}
	for token, color := range map[editor.TokenKind]ui.Color{
		editor.TokenKeyword: keyword, editor.TokenType: kind, editor.TokenFunction: call,
		editor.TokenString: call, editor.TokenNumber: call, editor.TokenConstant: kind, editor.TokenVariable: value,
	} {
		e.Tokens[token] = editor.TokenStyle{Color: color}
	}
	e.Tokens[editor.TokenText].Color = e.Text
	e.Tokens[editor.TokenHeading].Color = t.Text
	e.Tokens[editor.TokenPunctuation] = editor.TokenStyle{Color: t.TextMuted}
	e.Tokens[editor.TokenStrong] = editor.TokenStyle{Color: t.Text, Bold: true}
	e.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Color: t.Text, Italic: true}
	e.Tokens[editor.TokenLink] = editor.TokenStyle{Color: t.Focus}
	e.Tokens[editor.TokenComment] = editor.TokenStyle{Color: t.TextMuted, Italic: true}
	e.Tokens[editor.TokenDeleted] = editor.TokenStyle{Color: t.Text}
	e.Cursor = t.Focus
	e.Info, e.Modified = t.TextMuted, t.Accent
	e.Match, e.CurrentMatch = t.Focus.Alpha(0.12), t.Focus.Alpha(0.22)
	e.Occurrence, e.MatchingBracket = ui.Color{}, ui.Color{}
	return Scheme{UI: t, Editor: e}
}
