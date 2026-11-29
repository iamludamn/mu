package ui

import (
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) side(c *ui.Context) {
	t := c.Theme()
	side := ui.Column(c.Key("sidebar")).Width(theme.SidebarWidth).MinHeight(0).Background(t.Surface)
	if a.pinnedSidebar() {
		side.Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(t.Border)
	} else {
		side.FillWidth().Grow(1)
	}
	side.Role(ui.RoleNavigation).Label("笔记侧栏").Children(func() {
		ui.Column(c).Padding(17, 14, 12, 14).Gap(8).Children(func() {
			ui.SearchField(c, &a.query).Placeholder("搜索文件名或正文").Label("搜索笔记").
				Height(a.layout.target(33)).Radius(theme.Radius).Background(t.Background).OnChange(func() {
				a.filtered = make(map[string]*bool)
				a.buildTree()
			})
			b := ui.ButtonBase(c).Height(a.layout.target(33)).Radius(theme.Radius).Padding(0, 11).Gap(7).
				Justify(ui.Start).Background(t.Accent).TextColor(t.AccentText).Label("新建笔记").KeyShortcuts(commandKey(), ui.KeyN)
			b.Children(func() {
				icon(c, addIcon, 15, t.AccentText)
				ui.Text(c, "新建笔记").FontWeight(550).Grow(1).SingleLine()
				mono(c, shortcut("N")).TextColor(t.AccentText.Alpha(0.76))
			}).OnClick(func() { a.form(newNote, a.parentDir()) })
		})
		ui.Row(c).Padding(2, 11, 3, 16).Gap(2).Children(func() {
			ui.Text(c, "文件").FontSize(12).FontWeight(550).TextColor(t.TextMuted).Grow(1)
			a.tool(c, addFolderIcon, "新建文件夹").OnClick(func() { a.form(newFolder, a.parentDir()) })
			a.tool(c, sortIcon, "文件排序").PopoverMenuButton(func(m *ui.Menu) {
				for i, label := range []string{"按名称排序", "按修改时间排序"} {
					order := store.Order(i)
					if m.Item(label).Checked(order == a.order).Chosen() {
						a.order = order
						a.buildTree()
					}
				}
			}, ui.PopoverMenuButtonOptions{Panel: menuPanel})
		})
		ui.Scroll(c.Key("files")).Grow(1).MinHeight(0).Padding(0, 8, 8, 8).Children(func() {
			tree := ui.TreeBase(c)
			tree.Root.Label("文件树").Children(func() { a.treeRows(c, tree, ".") })
			if len(a.children["."]) == 0 {
				label := "目录为空"
				if strings.TrimSpace(a.query) != "" {
					label = "没有匹配的笔记"
				}
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Padding(12, 8)
			}
		})
		ui.Row(c).Padding(7, 9).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			quietButton(c, "命令面板").KeepFocus().Grow(1).Height(a.layout.target(30)).Padding(0, 7).Gap(8).KeyShortcuts(commandKey(), ui.KeyK).
				Children(func() {
					icon(c, commandIcon, 16, t.TextMuted)
					ui.Text(c, "命令面板").FontSize(12).TextColor(t.TextMuted).Grow(1)
					mono(c, shortcut("K")).Padding(1, 5).Border(1, t.Border).Radius(4)
				}).OnClick(a.openPalette)
		})
	})
}

func (a *App) treeRows(c *ui.Context, tree ui.TreeParts, parent string) {
	t := c.Theme()
	for _, e := range a.children[parent] {
		var open *bool
		if e.Dir {
			open = a.branch(e.Path)
		}
		c.Key(e.Path)
		item := tree.Item(open)
		chosen := a.selected == e.Path
		row := item.Row.Height(a.layout.target(32)).Padding(0, 5, 0, 7+float32(item.Depth())*14).Gap(6).
			Radius(theme.Radius).Label(e.Path).AccessSelected(chosen)
		if chosen || row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		menu := func(m *ui.Menu) { a.fileMenu(m, e) }
		row.PopoverMenu(menu, ui.PopoverMenuOptions{Panel: menuPanel}).Children(func() {
			if open != nil {
				arrow := ui.Icon(c, chevronIcon).Size(11, 11).TextColor(t.TextMuted)
				if *open {
					arrow.Rotate(90)
				}
				icon(c, folderIcon, 15, t.TextMuted)
			} else {
				ui.Box(c).Width(11)
				color := t.TextMuted
				if a.current == e.Path {
					color = theme.Blue
				}
				icon(c, fileIcon, 15, color)
			}
			ui.Text(c, path.Base(e.Path)).SingleLine().MinWidth(0).Grow(1).FontSize(13)
			if a.layout.touch || chosen || row.Hovered() || row.FocusWithin() {
				a.tool(c, moreIcon, e.Path+" 的操作").Size(a.layout.target(21), a.layout.target(22)).PopoverMenuButton(menu, ui.PopoverMenuButtonOptions{Panel: menuPanel})
			}
		}).OnClick(func() {
			if open != nil {
				a.selected = e.Path
				*open = !*open
			} else {
				a.report(a.open(e.Path))
			}
		})
		if open != nil {
			item.Group(func() { a.treeRows(c, tree, e.Path) })
		}
	}
}

func (a *App) fileMenu(m *ui.Menu, e store.Entry) {
	if e.Dir {
		if m.Item("在此新建笔记").Chosen() {
			a.form(newNote, e.Path)
		}
		if m.Item("在此新建文件夹").Chosen() {
			a.form(newFolder, e.Path)
		}
		m.Separator()
	}
	if m.Item("重命名").Chosen() {
		a.form(renameItem, e.Path)
	}
	if m.Item("删除…").Chosen() {
		a.form(deleteItem, e.Path)
	}
}
