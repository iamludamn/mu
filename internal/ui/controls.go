package ui

import (
	"runtime"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/assets"
	"github.com/iamludamn/mu/internal/theme"
)

func glyph(shape string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">` + shape + `</svg>`))
}

var (
	wordmark     = ui.MustParseSVG(assets.Wordmark)
	plusIcon     = glyph(`<path d="M12 4v16M4 12h16"/>`)
	linkIcon     = glyph(`<path d="M10 13a4 4 0 0 0 6 .5l3-3a4 4 0 0 0-5.7-5.7l-1.7 1.7M14 11a4 4 0 0 0-6-.5l-3 3a4 4 0 0 0 5.7 5.7l1.7-1.7"/>`)
	checkIcon    = glyph(`<path d="m4 12 5 5L20 6"/>`)
	backIcon     = glyph(`<path d="m15 5-7 7 7 7"/>`)
	homeIcon     = glyph(`<path d="m3 10 9-7 9 7M5 9v11h5v-6h4v6h5V9"/>`)
	gridIcon     = glyph(`<rect x="3.5" y="3.5" width="6.5" height="6.5" rx="1"/><rect x="14" y="3.5" width="6.5" height="6.5" rx="1"/><rect x="3.5" y="14" width="6.5" height="6.5" rx="1"/><rect x="14" y="14" width="6.5" height="6.5" rx="1"/>`)
	listIcon     = glyph(`<path d="M8.5 6h12m-12 6h12m-12 6h12M3.5 6h.5m-.5 6h.5m-.5 6h.5"/>`)
	filterIcon   = glyph(`<path d="M3 4.5h18L14 13v6l-4 2v-8z"/>`)
	fileIcon     = glyph(`<path d="M6 3h8l4 4v14H6zM14 3v5h4M9 12h6M9 16h5"/>`)
	cardFileIcon = glyph(`<path d="M5 3h9l6 6v11a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1zM14 3v6h6"/>`)
	chevronIcon  = glyph(`<path d="m6 10 6 6 6-6"/>`)
	composeIcon  = glyph(`<path d="M12 6H6a2 2 0 0 0-2 2v11a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2v-6M10 15l1-4 7.6-7.6a1.4 1.4 0 0 1 2 2L13 12.9z"/>`)
	sortIcon     = glyph(`<path d="M4 6h11M4 11h8M4 16h5m9-9v13m-3-3 3 3 3-3"/>`)
	settingsIcon = glyph(`<path d="M4 7h4m4 0h8M4 12h10m4 0h2M4 17h6m4 0h6"/><circle cx="10" cy="7" r="2"/><circle cx="16" cy="12" r="2"/><circle cx="12" cy="17" r="2"/>`)
	moreIcon     = glyph(`<circle cx="5" cy="12" r="1" fill="currentColor"/><circle cx="12" cy="12" r="1" fill="currentColor"/><circle cx="19" cy="12" r="1" fill="currentColor"/>`)
	moonIcon     = glyph(`<path d="M20 14a8.5 8.5 0 0 1-10-10 8.5 8.5 0 1 0 10 10Z"/>`)
	sunIcon      = glyph(`<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M5 5l1.5 1.5m11 11L19 19M5 19l1.5-1.5m11-11L19 5"/>`)
	searchIcon   = glyph(`<circle cx="10" cy="10" r="6"/><path d="m15 15 5 5"/>`)
	closeIcon    = glyph(`<path d="m6 6 12 12M6 18 18 6"/>`)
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
	return buttonWithFill(c, label, ui.Transparent)
}

func buttonWithFill(c *ui.Context, label string, fill ui.Color) ui.Element {
	b := ui.ButtonBase(c).Label(label).Radius(theme.Radius).Cursor(ui.CursorPointer)
	if b.Pressed() {
		fill = c.Theme().SurfacePressed
	} else if b.Hovered() {
		fill = c.Theme().SurfaceHover
	}
	return b.Background(fill)
}

func (a *App) tool(c *ui.Context, image *ui.SVG, label string) ui.Element {
	size := a.layout.target(26)
	b := quietButton(c, label).Size(size, size).Tooltip(label)
	return b.Children(func() { icon(c, image, 15, c.Theme().TextMuted) })
}

func menuPanel(t *ui.Theme) func(ui.Element) {
	return func(panel ui.Element) { panel.NoShadow().Radius(theme.Radius).Background(t.Surface) }
}
