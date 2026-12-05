package theme

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	Measure      = 560
	BodySize     = 15.5
	Leading      = 27.0 / BodySize
	ParagraphGap = 16
	CodeSize     = 13.5
	CodeLeading  = 21.0 / CodeSize
	Radius       = 6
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
var HeadingHeight = [...]float32{36, 30, 26, 24, 22, 21}

type Scheme struct {
	UI      *ui.Theme
	Editor  *editor.Theme
	texture *paperTexture
}

type Palette struct {
	Name        string
	Light, Dark Scheme
}

var (
	Paper    = &Palette{Name: "Paper", Light: paperScheme(false), Dark: paperScheme(true)}
	Classic  = &Palette{Name: "Classic", Light: classicScheme(false), Dark: classicScheme(true)}
	Palettes = [...]*Palette{Paper, Stone, Slate, Classic}
)

// ClassicLibraryLight places white note cards on a cool gray library canvas.
var ClassicLibraryLight = func() *ui.Theme {
	t := *Classic.Light.UI
	t.Background, t.Surface, t.SurfaceHover = ui.Hex("#EEEEEF"), ui.Hex("#FFFFFF"), ui.Hex("#F7F8F8")
	t.Border, t.TextMuted = ui.Hex("#DFE0E3"), ui.Hex("#555960")
	return &t
}()

func PaletteNamed(name string) *Palette {
	for _, p := range Palettes {
		if p.Name == name {
			return p
		}
	}
	return Paper
}

func paperScheme(dark bool) Scheme {
	p50, p100 := ui.Hex("#F3F1EC"), ui.Hex("#EDEBE6")
	p200, p300 := ui.Hex("#D9D7D2"), ui.Hex("#BFBDB9")
	p400, p500 := ui.Hex("#A3A19D"), ui.Hex("#888681")
	p600, p700 := ui.Hex("#6D6C67"), ui.Hex("#54524E")
	p800, p900 := ui.Hex("#3C3A36"), ui.Hex("#252420")

	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover, t.Border = p50, p100, p200, p200
	t.Text, t.TextMuted, t.Focus, t.Scrollbar = ui.Hex("#100F0D"), ui.Hex("#42403B"), p800, p500
	t.AccentHover, t.AccentPressed = p800, p700
	kind, call, value := p800, p700, p600
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface, t.SurfaceHover, t.Border = p900, p800, p700, p700
		t.Text, t.TextMuted, t.Focus, t.Scrollbar = p50, p200, p100, p400
		t.AccentHover, t.AccentPressed = p100, p200
		kind, call, value = p100, p300, p200
	}
	t.Accent, t.AccentText = t.Text, t.Background
	t.SurfacePressed = t.SurfaceHover
	s := finishScheme(t, t.Text, kind, call, value)
	s.Editor.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: t.Text, Bold: true}
	s.texture = sandpaper(t.Background)
	return s
}

func classicScheme(dark bool) Scheme {
	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover = ui.Hex("#F7F8F8"), ui.Hex("#EEEEEF"), ui.Hex("#E5E6E8")
	t.Text, t.TextMuted, t.Border = ui.Hex("#1E1E24"), ui.Hex("#555960"), ui.Hex("#D8DADF")
	t.Accent, t.AccentText, t.Focus = ui.Hex("#18181B"), ui.Hex("#FFFFFF"), ui.Hex("#1D4ED8")
	keyword, kind, call, value := ui.Hex("#6D28D9"), ui.Hex("#0369A1"), ui.Hex("#0F766E"), ui.Hex("#9A3412")
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface, t.SurfaceHover = ui.Hex("#111113"), ui.Hex("#18181B"), ui.Hex("#27272A")
		t.Text, t.TextMuted, t.Border = ui.Hex("#E4E4E7"), ui.Hex("#A1A1AA"), ui.Hex("#27272A")
		t.Accent, t.AccentText, t.Focus = ui.Hex("#FAFAFA"), ui.Hex("#09090B"), ui.Hex("#8AB4FF")
		keyword, kind, call, value = ui.Hex("#CDA6FC"), ui.Hex("#7BCCF0"), ui.Hex("#72CFC7"), ui.Hex("#EDB775")
	}
	t.SurfacePressed, t.AccentHover, t.AccentPressed = t.SurfaceHover, t.Accent, t.Accent
	return finishScheme(t, keyword, kind, call, value)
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
	e.Match, e.CurrentMatch = t.Focus.Alpha(0.12), t.Focus.Alpha(0.22)
	e.Occurrence, e.MatchingBracket = ui.Color{}, ui.Color{}
	return Scheme{UI: t, Editor: e}
}
