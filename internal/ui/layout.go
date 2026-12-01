package ui

import (
	"errors"
	"io/fs"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

type viewport struct {
	width, height float32
	touch         bool
	minTouch      float32
}

func (v viewport) target(desktop float32) float32 {
	if v.touch {
		return max(v.minTouch, desktop)
	}
	return desktop
}

func (a *App) View(c *ui.Context) {
	zoom := zoomFactors[actualSizeIndex+a.zoomStep]
	c.SetZoom(zoom)
	a.layout.minTouch = max(44, 44/zoom)
	scheme := a.Scheme()
	c.SetTheme(scheme.UI)
	w, h := c.Size()
	top, right, bottom, left := c.SafeArea()
	a.layout.width, a.layout.height = w-left-right, h-top-bottom
	state := a.state()
	if !a.dialog.open {
		a.shortcuts(c)
	}
	root := ui.Column(c).Fill().Background(scheme.UI.Background).Role(ui.RoleMain)
	if tile := scheme.PaperTile(); tile != nil {
		root.Draw(func(p *ui.Painter, r ui.Rect) {
			const size = theme.PaperTileSize
			for y := float32(0); y < r.H; y += size {
				for x := float32(0); x < r.W; x += size {
					part := ui.Rect{W: min(size, r.W-x), H: min(size, r.H-y)}
					p.ImageRegion(tile, part, ui.Rect{X: r.X + x, Y: r.Y + y, W: part.W, H: part.H}, ui.ImageOptions{})
				}
			}
			if !a.home && !a.page.outlineOpen && r.W >= theme.Measure+200 {
				margin := (r.W - theme.Measure - 96) / 2
				color := scheme.UI.Text.Alpha(0.065)
				if a.dark {
					color = ui.RGB(0, 0, 0).Alpha(0.22)
				}
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: margin, H: r.H}, color, 0)
				p.Fill(ui.Rect{X: r.X + r.W - margin, Y: r.Y, W: margin, H: r.H}, color, 0)
			}
		})
	}
	root.Children(func() {
		if a.home {
			a.messages(c, state)
			a.homepage(c)
		} else {
			a.noteNav(c)
			a.messages(c, state)
			ui.Row(c).Fill().MinHeight(0).Children(func() {
				width := a.layout.width
				compact := width < 640
				if a.page.outlineOpen && !compact {
					a.outlinePanel(c, false)
					width -= outlineWidth
				}
				a.workspace(c, scheme, width)
				if a.page.outlineOpen && compact {
					ui.ButtonBase(c.Key("dismiss-outline")).Label("Close outline").Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(scheme.UI.Text.Alpha(.08)).OnClick(func() { a.page.outlineOpen = false })
					a.outlinePanel(c, true)
				}
			})
		}
	})
	a.modal(c)
}

func (a *App) shortcuts(c *ui.Context) {
	a.zoomShortcuts(c)
	bind := func(key ui.Key, action func()) {
		c.OnWindowShortcut(commandKey(), key, func() {
			if !c.ShortcutRepeated() {
				action()
			}
		})
	}
	bind(ui.KeyK, a.openPalette)
	bind(ui.KeyN, a.newNote)
	bind(ui.KeyS, func() { a.report(a.Flush()) })
	bind(ui.KeyBackslash, a.showHome)
}

func (a *App) messages(c *ui.Context, state store.SaveState) {
	if state.Err == nil && a.notice == "" {
		return
	}
	t := c.Theme()
	panel := ui.Row(c).Padding(6, 14).Gap(8).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	if state.Err != nil {
		panel.Column().AlignItems(ui.Stretch)
	}
	panel.Children(func() {
		if state.Err != nil {
			message := state.Err.Error()
			if errors.Is(state.Err, fs.ErrNotExist) {
				message = "This note was removed from disk"
			}
			ui.Text(c, "Could not save · "+message).Role(ui.RoleAlert).FontSize(12).MinWidth(0)
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c, "Save as").Height(a.layout.target(28)).OnClick(func() { a.form(saveCopy, a.current) })
				ui.Button(c, "Discard changes").Height(a.layout.target(28)).OnClick(func() { a.form(discardDraft, a.current) })
				ui.Button(c, "Retry").Height(a.layout.target(28)).OnClick(func() { a.report(a.Flush()) })
			})
		} else {
			ui.Text(c, a.notice).Role(ui.RoleAlert).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0)
			a.tool(c, closeIcon, "Dismiss").OnClick(func() { a.notice = "" })
		}
	})
}

func (a *App) Scheme() theme.Scheme {
	if a.dark {
		return a.palette.Dark
	}
	return a.palette.Light
}

func (a *App) setAppearance(palette *theme.Palette, dark bool) {
	a.palette, a.dark = palette, dark
	if a.ThemeChanged != nil {
		a.ThemeChanged(a.Scheme())
	}
}

func (a *App) toggleTheme() {
	a.setAppearance(a.palette, !a.dark)
}
