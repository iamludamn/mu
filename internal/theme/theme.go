package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	LightBackground = "#FFFFFF"
	DarkBackground  = "#111113"
	SidebarWidth    = 240
	BarHeight       = 40
	Measure         = 700
	BodySize        = 15
	Leading         = 1.7
	Radius          = 6
	Mono            = "monospace"
)

var (
	Blue  = ui.Hex("#2563EB")
	Light = appearance(false)
	Dark  = appearance(true)
)

type Scheme struct {
	UI                       *ui.Theme
	Markdown, NarrowMarkdown *markdown.Theme
}

func appearance(dark bool) Scheme {
	t := ui.LightTheme()
	t.Background, t.Surface, t.SurfaceHover = ui.Hex(LightBackground), ui.Hex("#FAFAFA"), ui.Hex("#F4F4F5")
	t.Text, t.TextMuted, t.Border = ui.Hex("#09090B"), ui.Hex("#71717A"), ui.Hex("#E4E4E7")
	t.Accent, t.AccentText = ui.Hex("#18181B"), ui.Hex("#FFFFFF")
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface, t.SurfaceHover = ui.Hex(DarkBackground), ui.Hex("#18181B"), ui.Hex("#27272A")
		t.Text, t.TextMuted, t.Border = ui.Hex("#E4E4E7"), ui.Hex("#A1A1AA"), ui.Hex("#27272A")
		t.Accent, t.AccentText = ui.Hex("#FAFAFA"), ui.Hex("#09090B")
	}
	t.Font = "Inter, Segoe UI, Helvetica Neue, PingFang SC, Microsoft YaHei, Noto Sans CJK SC, sans-serif"
	t.FontSize, t.Radius = 13, Radius
	t.SurfacePressed, t.AccentHover, t.AccentPressed = t.SurfaceHover, t.Accent, t.Accent
	t.InactiveAccent, t.Focus, t.FocusRingWidth = t.Accent, Blue, 1
	t.Selection = Blue.Alpha(0.22)

	m := markdown.DefaultTheme(t)
	m.FontSize, m.LineHeight = BodySize, Leading
	m.CodeFont, m.CodeSize, m.CodeLineHeight = Mono, 13.5/BodySize, 1.5
	m.Link, m.Checkbox, m.QuoteBarWidth = Blue, t.Accent, 1
	if dark {
		m.Checkbox = Blue // MyGo draws a white tick over this fill.
	}
	m.CodeBackground, m.CodeBlockBackground, m.CodeBlockRadius = t.SurfaceHover, t.Surface, Radius
	m.CodeBlockPadding, m.BlockSpacing, m.ItemSpacing = 1, 0.85, 0.3
	m.TableHeader = t.Surface
	m.TableCellPadding = [2]float32{0.85, 0.48}
	m.Headings[0] = markdown.HeadingStyle{Size: 2.15, Weight: 700, Top: 1.4, Bottom: 0.8, Color: t.Text}
	m.Headings[1] = markdown.HeadingStyle{Size: 1.35, Weight: 650, Top: 1.65, Bottom: 0.6, Color: t.Text}
	m.CodeColors = &editor.Theme{Text: t.Text}
	m.CodeColors.Tokens[editor.TokenComment] = editor.TokenStyle{Color: t.TextMuted, Italic: true}
	m.CodeColors.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: t.Text, Bold: true}
	narrow := *m
	narrow.TableCellPadding[0], narrow.TableMaxColumn = 0.55, 13
	return Scheme{UI: t, Markdown: m, NarrowMarkdown: &narrow}
}
