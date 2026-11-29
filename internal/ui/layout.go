package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) View(c *ui.Context) {
	scheme := theme.Light
	if a.dark {
		scheme = theme.Dark
	}
	c.SetTheme(scheme.UI)
	a.md.Theme = scheme.Markdown
	state := a.state()
	if !a.dialog.open {
		a.shortcuts(c)
	}
	ui.Column(c).Fill().Children(func() {
		a.header(c, state)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			if a.sidebar {
				a.side(c)
			}
			ui.Column(c.Key("workspace")).Grow(1).MinWidth(0).Role(ui.RoleMain).Children(func() {
				a.messages(c, state)
				a.workspace(c)
			})
		})
	})
	a.modal(c)
}

func (a *App) shortcuts(c *ui.Context) {
	bind := func(key ui.Key, action func()) {
		c.OnWindowShortcut(ui.Cmd, key, func() {
			if !c.ShortcutRepeated() {
				action()
			}
		})
	}
	bind(ui.KeyK, a.openPalette)
	bind(ui.KeyN, func() { a.form(newNote, a.parentDir()) })
	bind(ui.KeyS, func() { a.report(a.Flush()) })
	bind(ui.KeyBackslash, func() { a.sidebar = !a.sidebar })
	bind(ui.KeyE, func() { a.setMode((a.mode + 1) % len(modes)) })
}

func (a *App) header(c *ui.Context, state store.SaveState) {
	t, bar := c.Theme(), c.TitleBar()
	ui.Row(c).Height(theme.BarHeight).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).AlignItems(ui.Stretch).Children(func() {
		left := bar.Left
		if a.sidebar {
			ui.Row(c).Width(theme.SidebarWidth).Shrink(0).Padding(0, 16, 0, left+16).Gap(9).DragWindow().
				Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
				ui.Box(c).Size(23, 23).Radius(5).Center().Background(t.Accent).Children(func() {
					ui.Text(c, "無").FontSize(15).FontWeight(650).TextColor(t.AccentText)
				})
				ui.Text(c, "Mu").FontSize(17).FontWeight(650)
			})
			left = 0
		}
		ui.Row(c).Padding(0, bar.Right+12, 0, left+10).Gap(9).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			tool(c, panelIcon, "折叠或展开侧栏").KeyShortcuts(ui.Cmd, ui.KeyBackslash).OnClick(func() { a.sidebar = !a.sidebar })
			crumb := a.rootName
			if a.current != "" {
				crumb += " / " + strings.ReplaceAll(a.current, "/", " / ")
			}
			mono(c, crumb).Grow(1).MinWidth(0).DragWindow().Tooltip(crumb)
			if a.current != "" {
				status := "SAVED"
				if state.Dirty {
					status = "UNSAVED"
				}
				mono(c, status).Role(ui.RoleStatus).FontSize(10).Shrink(0)
			}
			a.modeSwitch(c)
			if a.current != "" {
				mono(c, fmt.Sprintf("%d 字", a.words)).Shrink(0)
			}
			ui.Box(c).Size(1, 15).Background(t.Border)
			image, label := moonIcon, "切换到暗色主题"
			if a.dark {
				image, label = sunIcon, "切换到亮色主题"
			}
			tool(c, image, label).OnClick(a.toggleTheme)
		})
	})
}

func (a *App) modeSwitch(c *ui.Context) {
	t := c.Theme()
	parts := ui.SegmentedBase(c, &a.mode, len(modes))
	parts.Track.Label("显示模式").Height(27).Padding(2).Radius(theme.Radius).
		Background(t.Surface).Border(1, t.Border).AlignItems(ui.Stretch).Children(func() {
		for i, title := range modes {
			b := parts.Segment(i).Padding(0, 9).Radius(theme.Radius).Label(title)
			color := t.TextMuted
			if i == a.mode || b.Hovered() {
				b.Background(t.SurfaceHover)
				color = t.Text
			}
			b.Children(func() { ui.Text(c, title).FontSize(11).FontWeight(500).TextColor(color).SingleLine() })
		}
	}).OnChange(func() { a.focusEditor = a.mode != preview })
}

func (a *App) messages(c *ui.Context, state store.SaveState) {
	if state.Err == nil && a.notice == "" {
		return
	}
	t := c.Theme()
	ui.Row(c).Padding(6, 14).Gap(8).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		if state.Err != nil {
			ui.Text(c, "保存失败 · "+state.Err.Error()).Role(ui.RoleAlert).FontSize(12).Grow(1).MinWidth(0)
			ui.Button(c, "重试").OnClick(func() { a.report(a.Flush()) })
			ui.Button(c, "另存为").OnClick(func() { a.form(saveCopy, a.current) })
		} else {
			ui.Text(c, a.notice).Role(ui.RoleAlert).FontSize(12).Grow(1)
			tool(c, closeIcon, "关闭提示").OnClick(func() { a.notice = "" })
		}
	})
}

func (a *App) toggleTheme() {
	a.dark = !a.dark
	if a.ThemeChanged != nil {
		a.ThemeChanged(a.dark)
	}
}
