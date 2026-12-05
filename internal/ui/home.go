package ui

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

var libraryTheme = func() *ui.Theme {
	t := *theme.Classic.UI
	t.Accent, t.AccentText = t.SurfaceHover, t.Text
	t.Danger = ui.Hex("#A22C36")
	return &t
}()

func (a *App) homepage(c *ui.Context) {
	bar := c.TitleBar()
	pad := float32(24)
	if a.layout.width < 480 {
		pad = 16
	}
	margin := max(pad, (a.layout.width-1080)/2)
	width := max(1, a.layout.width-2*margin)
	ui.Themed(c.Key("home"), libraryTheme).Fill().Background(ui.Transparent).Label("Note library").Children(func() {
		ui.Row(c).Height(max(28, bar.Height)).Shrink(0).DragWindow()
		t := c.Theme()
		splitTools := width < 620+6*(a.layout.target(28)-28)
		splitSearch := width < 320
		ui.Column(c).Padding(0, margin, 10, margin).Gap(8).Shrink(0).Children(func() {
			ui.Row(c).Height(a.layout.target(42)).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Row(c).Grow(1).FillHeight().AlignItems(ui.Center).DragWindow().Children(func() {
					ui.Icon(c, wordmark).Size(64, 32).Shrink(0).Label("Mu").TextColor(t.Text)
				})
				if !splitTools {
					a.libraryTools(c)
				}
				if !splitSearch {
					a.searchBox(c, min(220, width*.4))
				}
				a.newNoteButton(c)
			})
			if splitSearch {
				a.searchBox(c, 0)
			}
			if splitTools {
				ui.Row(c).Justify(ui.End).Children(func() { a.libraryTools(c) })
			}
		})
		ui.Box(c).Height(1).Shrink(0).Background(theme.Hairline)
		ui.Column(c).Grow(1).MinHeight(0).Padding(18, margin, 0, margin).Children(func() {
			if a.folder != "" {
				quietButton(c, "Clear folder filter").Height(a.layout.target(28)).AlignSelf(ui.Start).
					Gap(6).Padding(0, 6).Margin(0, 0, 8, 0).Children(func() {
					mono(c, a.folder).MaxWidth(width - 44)
					icon(c, closeIcon, 12, t.TextMuted)
				}).OnClick(func() { a.folder = ""; a.refilterLibrary() })
			}
			a.libraryView(c, width)
		})
	})
}

func (a *App) libraryTools(c *ui.Context) {
	ui.Row(c).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
		a.viewSwitch(c)
		a.folderButton(c)
		a.tool(c, sortIcon, "Sort notes").PopoverMenuButton(func(m *ui.Menu) {
			for _, v := range []struct {
				label string
				order store.Order
			}{{"Last modified", store.ByModified}, {"File name", store.ByName}} {
				if m.Item(v.label).Checked(a.order == v.order).Chosen() {
					a.order = v.order
					a.refilterLibrary()
				}
			}
		}, endMenu(c.Theme()))
		if a.cloud.stateFile != "" {
			a.tool(c, cloudIcon, "Cloud sync").OnClick(func() { a.form(cloudSettings, "") })
		}
		a.settingsButton(c)
	})
}

func (a *App) newNoteButton(c *ui.Context) {
	t := c.Theme()
	buttonWithFill(c, "New note", t.Background).Height(a.layout.target(35)).Shrink(0).
		Radius(8).Border(1, theme.Hairline).Gap(6).Padding(0, 11).
		Tooltip("New note "+shortcut("N")).KeyShortcuts(commandKey(), ui.KeyN).
		Children(func() {
			icon(c, plusIcon, 15, t.Text)
			ui.Text(c, "New note").SingleLine().FontSize(13).FontWeight(550)
		}).OnClick(a.newNote)
}

func (a *App) settingsButton(c *ui.Context) {
	t := c.Theme()
	a.tool(c, settingsIcon, "Settings").PopoverMenuButton(func(m *ui.Menu) {
		m.Submenu("Keyboard sound", func(sub *ui.Menu) {
			for _, name := range keySoundNames {
				if sub.Item(name).Checked(a.keySound == name).Chosen() {
					a.setKeySound(name)
				}
			}
		})
	}, endMenu(t))
}

func (a *App) searchBox(c *ui.Context, width float32) {
	field := ui.SearchField(c.Key("library-search"), &a.query).Label("Search notes").Placeholder("Search notes").
		Height(a.layout.target(35)).Radius(8).Background(c.Theme().Background).OnChange(a.refilterLibrary)
	if width > 0 {
		field.Width(width)
	} else {
		field.FillWidth()
	}
}

func (a *App) viewSwitch(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(2).Radius(8).Border(1, theme.Hairline).Background(t.Background).Children(func() {
		for _, v := range []struct {
			label string
			icon  *ui.SVG
			list  bool
		}{{"List", listIcon, true}, {"Cards", gridIcon, false}} {
			selected := a.list == v.list
			fill, color := ui.Transparent, t.TextMuted
			if selected {
				fill, color = t.SurfaceHover, t.Text
			}
			buttonWithFill(c, v.label, fill).Size(a.layout.target(28), a.layout.target(27)).Tooltip(v.label).
				AccessSelected(selected).Children(func() { icon(c, v.icon, 14, color) }).OnClick(func() { a.list = v.list })
		}
	})
}

func (a *App) refilterLibrary() {
	a.rebuildLibrary()
	a.libraryTop()
}

func (a *App) libraryTop() {
	a.cardsScroll.ScrollIntoView(0)
	a.rowsScroll.ScrollIntoView(0)
}

func endMenu(t *ui.Theme) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{Panel: libraryMenuPanel(t), At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}
}

func libraryMenuPanel(t *ui.Theme) func(ui.Element) {
	return func(panel ui.Element) {
		panel.Background(t.Background).Border(1, theme.Hairline).Radius(9).
			NoShadow().Shadow(0, 6, 24, 0, t.Text.Alpha(.14))
	}
}

func (a *App) folderButton(c *ui.Context) {
	a.tool(c, filterIcon, "Filter by folder").PopoverMenuButton(func(m *ui.Menu) {
		choose := func(label, dir string) {
			if m.Item(label).Checked(a.folder == dir).Chosen() {
				a.folder = dir
				a.refilterLibrary()
			}
		}
		choose("All folders", "")
		for _, folder := range a.folders {
			choose(folder, folder)
		}
		m.Separator()
		if m.Item("New folder").Chosen() {
			a.form(newFolder, a.parentDir())
		}
		if a.folder != "" {
			if m.Item("Rename folder").Chosen() {
				a.form(renameItem, a.folder)
			}
			if m.Item("Delete folder…").Chosen() {
				a.form(deleteItem, a.folder)
			}
		}
	}, endMenu(c.Theme()))
}

func (a *App) libraryView(c *ui.Context, width float32) {
	if len(a.library) == 0 {
		message := "No notes yet"
		if strings.TrimSpace(a.query) != "" {
			message = "No matching notes"
		}
		ui.Text(c, message).FontSize(13).TextColor(c.Theme().TextMuted).Padding(0, 0, 12, 0)
	}
	now := time.Now()
	dates := datesAt(now)
	c.After(dates.tomorrow.Sub(now))
	const gap = 16
	cols := min(3, max(1, int((width+gap)/(220+gap))))
	tile := (width - gap*float32(cols-1)) / float32(cols)
	key, scroll, spacing := "cards", &a.cardsScroll, float32(gap)
	if a.list {
		cols = 1
		key, scroll, spacing = "rows", &a.rowsScroll, 4
	}
	notes := a.library
	rows := a.grid.arrange(notes, cols, a.order, dates)
	list := ui.List(c.Key(key), scroll, len(rows), func(i int) {
		row := rows[i]
		if row.heading != "" {
			top := float32(8)
			if i == 0 {
				top = 0
			}
			ui.Text(c, row.heading).Role(ui.RoleHeading).Level(2).FontSize(16).FontWeight(600).Padding(top, 0, 12, 0)
		}
		items := ui.Row(c).Padding(0, 0, spacing, 0).Gap(gap)
		items.Children(func() {
			for index := row.start; index < row.end; index++ {
				e := notes[index]
				stamp := dates.stamp(e.Modified)
				if a.list {
					a.noteRow(c, e, stamp)
				} else {
					a.noteCard(c, e, tile, stamp)
				}
			}
		})
	}).Scrollbars(false).Grow(1).MinHeight(0).Label("Notes")
	if a.layout.touch {
		refresh := ui.Local(list, "refresh", func() ui.RefreshState { return ui.RefreshState{} })
		if list.PullToRefresh(refresh) {
			a.Refresh()
			refresh.Refreshing = false
			c.Invalidate()
		}
	}
}

// Keep geometry fixed as the pointer moves between notes.
func (a *App) noteButton(c *ui.Context, e store.Entry) ui.Element {
	t := c.Theme()
	radius := float32(12)
	if a.list {
		radius = 6
	}
	b := ui.ButtonBase(c.Key(e.Path)).Label(e.Path).Description(e.Title()).Tooltip(e.Path).
		Cursor(ui.CursorPointer).Radius(radius).Background(t.Background).Border(1, theme.Hairline).
		FocusRing(true).FocusRingColor(t.Focus).FocusRingOffset(-2)
	switch {
	case b.Pressed():
		b.BorderColor(theme.Hairline.Mix(t.TextMuted, .42))
	case b.Hovered(), b.FocusWithin():
		b.BorderColor(theme.Hairline.Mix(t.TextMuted, .24)).Shadow(0, 2, 8, 0, t.Text.Alpha(.06))
	}
	b.PopoverMenu(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, ui.PopoverMenuOptions{Panel: libraryMenuPanel(t)})
	return b.OnClick(func() { a.report(a.open(e.Path)) })
}

func (a *App) noteMenu(m *ui.Menu, name string) {
	if m.Item("Open").Chosen() {
		a.report(a.open(name))
	}
	if m.Item("Rename").Chosen() {
		a.form(renameItem, name)
	}
	m.Separator()
	if m.Item("Delete…").Danger().Chosen() {
		a.form(deleteItem, name)
	}
}

func (a *App) more(c *ui.Context, e store.Entry) {
	toolButton(c, moreIcon, e.Path+" actions", a.layout.target(29), 17).Shrink(0).
		PopoverMenuButton(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, endMenu(c.Theme()))
}

func (a *App) noteRow(c *ui.Context, e store.Entry, stamp string) {
	excerptColor := c.Theme().TextMuted
	b := a.noteButton(c, e).FillWidth().Height(a.layout.target(62)).AlignItems(ui.Center).Padding(0, 8).Gap(10)
	b.Children(func() {
		label := e.Title()
		if detail := a.titleDetail(e); detail != "" {
			label += " · " + detail
		}
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Gap(3).Children(func() {
			ui.Text(c, label).FontSize(15).FontWeight(600).SingleLine()
			if e.Excerpt != "" {
				ui.Text(c, strings.Join(strings.Fields(e.Excerpt), " ")).FontSize(13).TextColor(excerptColor).SingleLine()
			}
		})
		mono(c, stamp).Shrink(0)
		a.more(c, e)
	})
}
