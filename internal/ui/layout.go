package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

type viewport struct {
	width, height float32
	touch         bool
}

func (v viewport) target(desktop float32) float32 {
	if v.touch {
		return max(44, desktop)
	}
	return desktop
}

func (a *App) pinnedSidebar() bool { return a.layout.width >= 900 && a.sidebar }

func (a *App) toggleSidebar() {
	if a.layout.width < 900 {
		a.drawer = !a.drawer
	} else {
		a.sidebar = !a.sidebar
	}
}

func (a *App) View(c *ui.Context) {
	scheme := theme.Light
	if a.dark {
		scheme = theme.Dark
	}
	c.SetTheme(scheme.UI)
	w, h := c.Size()
	top, right, bottom, left := c.SafeArea()
	a.layout.width, a.layout.height = w-left-right, h-top-bottom
	if a.layout.width >= 900 {
		a.drawer = false
	}
	state := a.state()
	if !a.dialog.open {
		a.shortcuts(c)
	}
	ui.Column(c).Fill().Children(func() {
		a.header(c, state)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			if a.pinnedSidebar() {
				a.side(c)
			}
			ui.Column(c.Key("workspace")).Grow(1).MinWidth(0).Role(ui.RoleMain).Children(func() {
				a.messages(c, state)
				a.workspace(c, scheme)
			})
		})
	})
	if a.drawer && !a.dialog.open {
		ui.DialogBase(c.Key("files-drawer"), &a.drawer, func(back, panel ui.Element) {
			t := c.Theme()
			back.Justify(ui.Start).AlignItems(ui.Start).Background(ui.RGBA(9, 9, 11, 0.22))
			panel.Width(theme.SidebarWidth+left).FillHeight().Padding(top, 0, bottom, left).Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Label("浏览笔记")
			ui.Row(c).Height(a.barHeight()).Padding(0, 6, 0, 16).Gap(9).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				brand(c)
				ui.Spacer(c)
				a.tool(c, closeIcon, "收起侧栏").OnClick(a.toggleSidebar)
			})
			a.side(c)
		})
	}
	a.modal(c)
}

func (a *App) shortcuts(c *ui.Context) {
	bind := func(key ui.Key, action func()) {
		c.OnWindowShortcut(commandKey(), key, func() {
			if !c.ShortcutRepeated() {
				action()
			}
		})
	}
	bind(ui.KeyK, a.openPalette)
	bind(ui.KeyN, func() { a.form(newNote, a.parentDir()) })
	bind(ui.KeyS, func() { a.report(a.Flush()) })
	bind(ui.KeyBackslash, a.toggleSidebar)
	bind(ui.KeyE, func() { a.setMode((a.mode + 1) % len(modes)) })
}

func (a *App) barHeight() float32 {
	if a.layout.touch {
		return 56
	}
	return theme.BarHeight
}

func brand(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).Size(23, 23).Radius(5).Center().Background(t.Accent).Children(func() {
		ui.Text(c, "無").FontSize(15).FontWeight(650).TextColor(t.AccentText)
	})
	ui.Text(c, "Mu").FontSize(17).FontWeight(650)
}

func (a *App) header(c *ui.Context, state store.SaveState) {
	t, bar := c.Theme(), c.TitleBar()
	narrow := a.layout.width < 600
	ui.Row(c).Height(a.barHeight()).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).AlignItems(ui.Stretch).Children(func() {
		left := bar.Left
		if a.pinnedSidebar() {
			ui.Row(c).Width(theme.SidebarWidth).Shrink(0).Padding(0, 16, 0, left+16).Gap(9).DragWindow().
				Background(t.Surface).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() { brand(c) })
			left = 0
		}
		ui.Row(c).Padding(0, bar.Right+8, 0, left+6).Gap(8).Grow(1).MinWidth(0).AlignItems(ui.Center).Children(func() {
			a.tool(c, panelIcon, "折叠或展开侧栏").KeyShortcuts(commandKey(), ui.KeyBackslash).OnClick(a.toggleSidebar)
			crumb := a.rootName
			if a.current != "" {
				crumb += " / " + strings.ReplaceAll(a.current, "/", " / ")
			}
			label := crumb
			if narrow && a.current != "" {
				label = path.Base(a.current)
			}
			mono(c, label).Grow(1).MinWidth(0).DragWindow().Tooltip(crumb)
			if a.current != "" {
				status := "SAVED"
				if state.Dirty {
					status = "UNSAVED"
				}
				mono(c, status).Role(ui.RoleStatus).FontSize(10).Shrink(0)
			}
			if !narrow {
				a.modeSwitch(c)
				a.wordCount(c)
				ui.Box(c).Size(1, 15).Background(t.Border)
			}
			image, label := moonIcon, "切换到暗色主题"
			if a.dark {
				image, label = sunIcon, "切换到亮色主题"
			}
			a.tool(c, image, label).OnClick(a.toggleTheme)
		})
	})
	if narrow {
		ui.Row(c).Height(a.barHeight()).Shrink(0).Padding(0, 12).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			a.modeSwitch(c)
			ui.Spacer(c)
			a.wordCount(c)
		})
	}
}

func (a *App) wordCount(c *ui.Context) {
	if a.current != "" {
		mono(c, fmt.Sprintf("%d 字", a.words)).Shrink(0)
	}
}

func (a *App) modeSwitch(c *ui.Context) {
	t := c.Theme()
	parts := ui.SegmentedBase(c, &a.mode, len(modes))
	height, pad := float32(27), float32(2)
	if a.layout.touch {
		height, pad = 46, 0
	}
	parts.Track.Label("显示模式").Height(height).Padding(pad).Radius(theme.Radius).
		Background(t.Surface).Border(1, t.Border).AlignItems(ui.Stretch).Children(func() {
		for i, title := range modes {
			b := parts.Segment(i).Padding(0, 9).Radius(theme.Radius).Label(title)
			if a.layout.touch {
				b.MinWidth(48)
			}
			color := t.TextMuted
			if i == a.mode || b.Hovered() {
				b.Background(t.SurfaceHover)
				color = t.Text
			}
			b.Children(func() { ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(color).SingleLine() })
		}
	}).OnChange(func() { a.setMode(a.mode) })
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
				message = "磁盘上的笔记已被移除"
			}
			ui.Text(c, "保存失败 · "+message).Role(ui.RoleAlert).FontSize(12).MinWidth(0)
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c, "另存为").Height(a.layout.target(28)).OnClick(func() { a.form(saveCopy, a.current) })
				ui.Button(c, "放弃更改").Height(a.layout.target(28)).OnClick(func() { a.form(discardDraft, a.current) })
				ui.Button(c, "重试").Height(a.layout.target(28)).OnClick(func() { a.report(a.Flush()) })
			})
		} else {
			ui.Text(c, a.notice).Role(ui.RoleAlert).FontSize(12).TextColor(t.Text).Grow(1).MinWidth(0)
			a.tool(c, closeIcon, "关闭提示").OnClick(func() { a.notice = "" })
		}
	})
}

func (a *App) toggleTheme() {
	a.dark = !a.dark
	if a.ThemeChanged != nil {
		a.ThemeChanged(a.dark)
	}
}
