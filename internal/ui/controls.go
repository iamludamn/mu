package ui

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/theme"
)

func glyph(shape string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + shape + `</svg>`))
}

var (
	panelIcon     = glyph(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M9 4v16"/>`)
	fileIcon      = glyph(`<path d="M6 3h8l4 4v14H6zM14 3v5h4M9 12h6M9 16h5"/>`)
	folderIcon    = glyph(`<path d="M3 7V5h6l2 2h10v12H3z"/>`)
	addFolderIcon = glyph(`<path d="M3 7V5h6l2 2h10v12H3zM12 10v6m-3-3h6"/>`)
	chevronIcon   = glyph(`<path d="m9 6 6 6-6 6"/>`)
	addIcon       = glyph(`<path d="M12 5v14M5 12h14"/>`)
	sortIcon      = glyph(`<path d="M4 6h11M4 11h8M4 16h5m9-9v13m-3-3 3 3 3-3"/>`)
	moreIcon      = glyph(`<circle cx="5" cy="12" r="1" fill="currentColor"/><circle cx="12" cy="12" r="1" fill="currentColor"/><circle cx="19" cy="12" r="1" fill="currentColor"/>`)
	moonIcon      = glyph(`<path d="M20 14a8.5 8.5 0 0 1-10-10 8.5 8.5 0 1 0 10 10Z"/>`)
	sunIcon       = glyph(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/>`)
	commandIcon   = glyph(`<rect x="2.5" y="5" width="19" height="14" rx="2"/><path d="m6 9 3 3-3 3m6 0h5"/>`)
	searchIcon    = glyph(`<circle cx="10" cy="10" r="6"/><path d="m15 15 5 5"/>`)
	timeIcon      = glyph(`<circle cx="12" cy="12" r="8.5"/><path d="M12 7v5l3 2"/>`)
	closeIcon     = glyph(`<path d="m6 6 12 12M6 18 18 6"/>`)
)

func shortcut(key string) string {
	if commandKey() == ui.Super {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

func commandKey() ui.Modifiers {
	if runtime.GOOS == "ios" {
		return ui.Super
	}
	return ui.Cmd
}

func icon(c *ui.Context, image *ui.SVG, size float32, color ui.Color) {
	ui.Icon(c, image).Size(size, size).Shrink(0).TextColor(color)
}

func mono(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).Font(theme.Mono).FontSize(11).TextColor(c.Theme().TextMuted).SingleLine()
}

func quietButton(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c).Label(label).Radius(theme.Radius).Cursor(ui.CursorPointer)
	if b.Hovered() || b.Pressed() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

func (a *App) tool(c *ui.Context, image *ui.SVG, label string) ui.Element {
	size := a.layout.target(26)
	b := quietButton(c, label).Size(size, size).Tooltip(label)
	return b.Children(func() { icon(c, image, 15, c.Theme().TextMuted) })
}

func menuPanel(panel ui.Element) { panel.NoShadow().Radius(theme.Radius) }
