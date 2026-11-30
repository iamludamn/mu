package ui

import (
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) homepage(c *ui.Context) {
	t, bar := c.Theme(), c.TitleBar()
	pad := float32(32)
	if a.layout.width < 620 {
		pad = 16
	}
	margin := max(pad, (a.layout.width-1080)/2)
	width := a.layout.width - 2*margin
	ui.Column(c.Key("home")).Fill().Background(t.Surface).Label("笔记首页").Children(func() {
		ui.Row(c).Height(max(28, bar.Height)).Shrink(0).DragWindow()
		ui.Column(c).Grow(1).MinHeight(0).Padding(0, margin).Children(func() {
			ui.Row(c).Height(a.layout.target(42)).Gap(10).Children(func() {
				ui.Text(c, "Mu").FontSize(27).FontWeight(650).Grow(1).DragWindow()
				image, label := moonIcon, "切换到暗色主题"
				if a.dark {
					image, label = sunIcon, "切换到亮色主题"
				}
				a.tool(c, image, label).OnClick(a.toggleTheme)
				ui.ButtonBase(c).Label("新建笔记").Height(a.layout.target(32)).Padding(0, 12).Gap(6).Radius(theme.Radius).
					Background(t.Accent).KeyShortcuts(commandKey(), ui.KeyN).Children(func() {
					icon(c, addIcon, 14, t.AccentText)
					ui.Text(c, "新建笔记").FontSize(13).FontWeight(550).TextColor(t.AccentText)
				}).OnClick(func() { a.form(newNote, a.parentDir()) })
			})
			ui.Box(c).Height(22).Shrink(0)
			compact := width < 465
			if compact {
				a.searchBox(c, 0)
			}
			ui.Row(c).Height(a.layout.target(40) + 6).Gap(5).Children(func() {
				a.viewSwitch(c)
				ui.Spacer(c)
				if !compact {
					a.searchBox(c, min(224, width*0.34))
				}
				a.folderButton(c)
				a.tool(c, sortIcon, "笔记排序").PopoverMenuButton(func(m *ui.Menu) {
					for _, v := range []struct {
						label string
						order store.Order
					}{{"最近修改", store.ByModified}, {"按文件名", store.ByName}} {
						if m.Item(v.label).Checked(a.order == v.order).Chosen() {
							a.order = v.order
							a.refilterLibrary()
						}
					}
				}, endMenu())
			})
			if a.folder != "" {
				quietButton(c, "清除文件夹筛选").Height(a.layout.target(28)).AlignSelf(ui.Start).Gap(6).Padding(0, 6).Children(func() {
					mono(c, a.folder).MaxWidth(width - 44)
					icon(c, closeIcon, 12, t.TextMuted)
				}).OnClick(func() { a.folder = ""; a.refilterLibrary() })
			}
			ui.Box(c).Height(12).Shrink(0)
			a.libraryView(c, width)
		})
	})
}

func (a *App) searchBox(c *ui.Context, width float32) {
	field := ui.SearchField(c.Key("library-search"), &a.query).Label("搜索笔记").Placeholder("搜索文件名或正文").
		Height(a.layout.target(32)).Radius(theme.Radius).Background(c.Theme().Background).OnChange(a.refilterLibrary)
	if width > 0 {
		field.Width(width)
	} else {
		field.FillWidth()
	}
}

func (a *App) viewSwitch(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(2).Radius(theme.Radius).Background(t.SurfaceHover).Children(func() {
		for _, v := range []struct {
			label string
			icon  *ui.SVG
			list  bool
		}{{"列表", listIcon, true}, {"卡片", gridIcon, false}} {
			selected := a.list == v.list
			b := quietButton(c, v.label).Height(a.layout.target(27)).Padding(0, 9).Gap(4).AccessSelected(selected)
			color := t.TextMuted
			if selected {
				b.Background(t.Background).Border(1, t.Border)
				color = t.Text
			}
			b.Children(func() { icon(c, v.icon, 13, color); ui.Text(c, v.label).FontSize(12).TextColor(color) }).
				OnClick(func() { a.list = v.list })
		}
	})
}

func (a *App) refilterLibrary() {
	a.rebuildLibrary()
	a.cardsScroll.ScrollIntoView(0)
	a.rowsScroll.ScrollIntoView(0)
}

func endMenu() ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{Panel: menuPanel, At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}
}

func (a *App) folderButton(c *ui.Context) {
	a.tool(c, filterIcon, "文件夹筛选").PopoverMenuButton(func(m *ui.Menu) {
		choose := func(label, dir string) {
			if m.Item(label).Checked(a.folder == dir).Chosen() {
				a.folder = dir
				a.refilterLibrary()
			}
		}
		choose("所有文件夹", "")
		for _, folder := range a.folders {
			choose(folder, folder)
		}
		m.Separator()
		if m.Item("新建文件夹").Chosen() {
			a.form(newFolder, a.parentDir())
		}
		if a.folder != "" {
			if m.Item("重命名文件夹").Chosen() {
				a.form(renameItem, a.folder)
			}
			if m.Item("删除文件夹…").Chosen() {
				a.form(deleteItem, a.folder)
			}
		}
	}, endMenu())
}

func (a *App) libraryView(c *ui.Context, width float32) {
	t := c.Theme()
	if len(a.library) == 0 {
		msg := "还没有笔记"
		if a.query != "" {
			msg = "没有匹配的笔记"
		} else if a.folder != "" {
			msg = "这个文件夹还没有笔记"
		}
		ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Padding(60, 0).Children(func() {
			ui.Text(c, msg).FontSize(14).TextColor(t.TextMuted)
		})
		return
	}
	now := time.Now()
	cols := 1
	const gap = float32(14)
	if !a.list {
		cols = max(1, min(4, int((width+gap)/(208+gap))))
	}
	tile := (width - gap*float32(cols-1)) / float32(cols)
	rows := a.library
	key, scroll, spacing := "cards", &a.cardsScroll, gap
	if a.list {
		key, scroll, spacing = "rows", &a.rowsScroll, 2
	}
	ui.List(c.Key(key), scroll, (len(rows)+cols-1)/cols, func(i int) {
		ui.Row(c).Padding(0, 0, spacing, 0).Gap(gap).Children(func() {
			for _, e := range rows[i*cols : min(len(rows), (i+1)*cols)] {
				if a.list {
					a.noteRow(c, e, width, now)
				} else {
					a.noteCard(c, e, tile, now)
				}
			}
		})
	}).Grow(1).MinHeight(0).Label("笔记集合")
}

func (a *App) noteButton(c *ui.Context, e store.Entry) ui.Element {
	b := quietButton(c.Key(e.Path), e.Path).Tooltip(e.Path)
	b.PopoverMenu(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, ui.PopoverMenuOptions{Panel: menuPanel})
	return b.OnClick(func() { a.report(a.open(e.Path)) })
}

func (a *App) noteMenu(m *ui.Menu, name string) {
	if m.Item("重命名").Chosen() {
		a.form(renameItem, name)
	}
	if m.Item("删除…").Chosen() {
		a.form(deleteItem, name)
	}
}

func (a *App) more(c *ui.Context, e store.Entry, owner ui.Element) {
	button := a.tool(c, moreIcon, e.Path+" 的操作")
	if !a.layout.touch && !owner.Hovered() && !owner.FocusWithin() && !button.Hovered() {
		button.Opacity(0)
	}
	button.PopoverMenuButton(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, endMenu())
}

func (a *App) noteCard(c *ui.Context, e store.Entry, width float32, now time.Time) {
	t := c.Theme()
	b := a.noteButton(c, e).Column().Width(width).Height(222).AlignItems(ui.Stretch).Justify(ui.Start).
		Padding(10, 16, 15, 16).Border(1, t.Border).Clip()
	if !b.Hovered() && !b.Pressed() {
		b.Background(t.Background)
	}
	b.Children(func() {
		ui.Row(c).Height(a.layout.target(28)).Children(func() {
			icon(c, fileIcon, 17, t.TextMuted)
			ui.Spacer(c)
			a.more(c, e, b)
		})
		ui.Text(c, e.Title()).Font(theme.ProseFont).FontSize(17).FontWeight(700).MaxLines(2).Margin(5, 0, 3, 0)
		ui.Row(c).Gap(8).Children(func() {
			mono(c, relativeTime(e.Modified, now)).Shrink(0)
			if dir := path.Dir(e.Path); a.titleCounts[e.Title()] > 1 && dir != "." {
				mono(c, dir).MinWidth(0)
			}
		})
		if e.Excerpt != "" {
			ui.Text(c, e.Excerpt).Font(theme.ProseFont).FontSize(14).LineHeight(1.55).TextColor(t.TextMuted).MaxLines(4).Margin(12, 0, 0, 0).MinHeight(0)
		}
	})
}

func (a *App) noteRow(c *ui.Context, e store.Entry, width float32, now time.Time) {
	t := c.Theme()
	b := a.noteButton(c, e).FillWidth().Height(a.layout.target(36)).Padding(0, 7).Gap(12).Justify(ui.Start)
	b.Children(func() {
		label := e.Title()
		if dir := path.Dir(e.Path); a.titleCounts[label] > 1 && dir != "." {
			label = dir + " / " + label
		}
		ui.Text(c, label).Width(min(206, width*0.28)).MinWidth(0).FontSize(14).FontWeight(600).SingleLine()
		ui.Text(c, strings.Join(strings.Fields(e.Excerpt), " ")).Grow(1).MinWidth(0).FontSize(13).TextColor(t.TextMuted).SingleLine()
		mono(c, relativeTime(e.Modified, now)).Shrink(0)
		a.more(c, e, b)
	})
}
