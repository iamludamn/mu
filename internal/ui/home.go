package ui

import (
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
	ui.Column(c.Key("home")).Fill().Label("Note library").Children(func() {
		ui.Row(c).Height(max(28, bar.Height)).Shrink(0).DragWindow()
		ui.Column(c).Grow(1).MinHeight(0).Padding(0, margin).Children(func() {
			ui.Row(c).Height(a.layout.target(42)).Gap(10).Children(func() {
				ui.Row(c).Grow(1).FillHeight().AlignItems(ui.Center).DragWindow().Children(func() {
					ui.Icon(c, wordmark).Size(64, 32).Shrink(0).Label("Mu").TextColor(t.Text)
				})
				a.paletteButton(c)
				image, label := moonIcon, "Switch to dark mode"
				if a.dark {
					image, label = sunIcon, "Switch to light mode"
				}
				a.tool(c, image, label).OnClick(a.toggleTheme)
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
				}, endMenu(t))
			})
			if a.folder != "" {
				quietButton(c, "Clear folder filter").Height(a.layout.target(28)).AlignSelf(ui.Start).Gap(6).Padding(0, 6).Children(func() {
					mono(c, a.folder).MaxWidth(width - 44)
					icon(c, closeIcon, 12, t.TextMuted)
				}).OnClick(func() { a.folder = ""; a.refilterLibrary() })
			}
			ui.Box(c).Height(12).Shrink(0)
			a.libraryView(c, width)
		})
	})
}

func (a *App) paletteButton(c *ui.Context) {
	t := c.Theme()
	b := buttonWithFill(c, "Color palette", t.Surface).Tooltip("Color palette").
		Height(a.layout.target(26)).Padding(0, 8).Gap(6).Border(1, t.Border)
	b.Children(func() {
		ui.Box(c).Size(12, 12).Shrink(0).Radius(6).Background(t.Background).Border(1, t.TextMuted)
		ui.Text(c, a.palette.Name).FontSize(12).TextColor(t.Text)
		icon(c, chevronIcon, 10, t.TextMuted)
	}).PopoverMenuButton(func(m *ui.Menu) {
		for _, palette := range theme.Palettes {
			if m.Item(palette.Name).Checked(a.palette == palette).Chosen() {
				a.setAppearance(palette, a.dark)
			}
		}
	}, endMenu(t))
}

func (a *App) searchBox(c *ui.Context, width float32) {
	field := ui.SearchField(c.Key("library-search"), &a.query).Label("Search notes").Placeholder("Search names or text").
		Height(a.layout.target(32)).Radius(theme.Radius).OnChange(a.refilterLibrary)
	if width > 0 {
		field.Width(width)
	} else {
		field.FillWidth()
	}
}

func (a *App) viewSwitch(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Padding(2).Radius(theme.Radius).Border(1, t.Border).Background(t.Surface).Children(func() {
		for _, v := range []struct {
			label string
			icon  *ui.SVG
			list  bool
		}{{"List", listIcon, true}, {"Cards", gridIcon, false}} {
			selected := a.list == v.list
			b := quietButton(c, v.label).Height(a.layout.target(27)).MinWidth(a.layout.target(0)).Padding(0, 9).Gap(4).AccessSelected(selected)
			color := t.TextMuted
			if selected {
				b.Background(t.Accent)
				color = t.AccentText
			}
			b.Children(func() { icon(c, v.icon, 13, color); ui.Text(c, v.label).FontSize(12).TextColor(color) }).
				OnClick(func() { a.list = v.list })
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
	return ui.PopoverMenuButtonOptions{Panel: menuPanel(t), At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}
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
	if len(a.library) == 0 && strings.TrimSpace(a.query) != "" {
		ui.Text(c, "No matching notes").FontSize(13).TextColor(c.Theme().TextMuted).Padding(0, 0, 12, 0)
	}
	now := time.Now()
	dates := datesAt(now)
	c.After(dates.tomorrow.Sub(now))
	gap := float32(12)
	if !a.list && a.palette == theme.Classic {
		gap = 24
	}
	cols := max(1, min(4, int((width+gap)/(208+gap))))
	key, scroll, spacing := "cards", &a.cardsScroll, gap
	height := float32(158)
	if a.layout.touch {
		height = 176
	}
	if a.palette == theme.Classic && !a.list {
		cols = max(1, int((width+gap)/(192+gap)))
	}
	if a.list {
		cols, key, scroll, spacing, height = 1, "rows", &a.rowsScroll, 4, 62
	}
	tile := (width - gap*float32(cols-1)) / float32(cols)
	if a.palette == theme.Classic && !a.list {
		tile = min(tile, 216)
		height = tile * 1.25
	}
	notes := a.library
	rows := a.grid.arrange(notes, cols, a.order, dates)
	list := ui.List(c.Key(key), scroll, len(rows), func(i int) {
		row := rows[i]
		if row.heading != "" {
			top := float32(12)
			if i == 0 {
				top = 0
			}
			ui.Text(c, row.heading).Role(ui.RoleHeading).Level(2).FontSize(18).FontWeight(650).Padding(top, 0, 9, 0)
		}
		items := ui.Row(c).Padding(0, 0, spacing, 0).Gap(gap)
		items.Children(func() {
			for index := row.start; index < row.end; index++ {
				if index == -1 {
					a.blankNote(c, tile, height)
				} else if a.list {
					e := notes[index]
					a.noteRow(c, e, height, dates.stamp(e.Modified))
				} else {
					e := notes[index]
					a.noteCard(c, e, tile, height, dates.stamp(e.Modified))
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
func (a *App) libraryButton(c *ui.Context, label string, fill ui.Color) ui.Element {
	t := c.Theme()
	radius := float32(theme.Radius)
	if a.list {
		radius = 3
	}
	if a.palette == theme.Paper && fill == t.Surface {
		fill = ui.RGB(255, 254, 250).Alpha(0.46)
		if a.dark {
			fill = ui.RGB(255, 253, 248).Alpha(0.075)
		}
	}
	b := ui.ButtonBase(c).Label(label).Cursor(ui.CursorPointer).Radius(radius).
		Background(fill).Border(1, t.Border).FocusRing(true).FocusRingColor(t.Focus).FocusRingOffset(-2)
	ink := ui.RGB(30, 27, 24).Alpha(0.14)
	highlight := ui.RGB(255, 255, 255).Alpha(0.45)
	if t == theme.ClassicLibraryLight {
		ink = ui.RGB(0, 0, 0).Alpha(0.06)
	}
	if a.dark {
		ink = ui.RGB(0, 0, 0).Alpha(0.36)
		highlight = ui.RGB(255, 255, 255).Alpha(0.10)
	}
	switch {
	case b.Pressed():
		b.BorderColor(t.Border.Mix(t.TextMuted, 0.48)).InsetShadow(0, 1, 3, 0, ink)
	case b.Hovered():
		b.BorderColor(t.Border.Mix(t.TextMuted, 0.48)).Shadow(0, 2, 4, 0, ink).InsetShadow(0, 1, 0, 0, highlight)
	default:
		b.Shadow(0, 1, 2, 0, ink).InsetShadow(0, 1, 0, 0, highlight)
	}
	return b
}

func (a *App) blankNote(c *ui.Context, width, height float32) {
	t := c.Theme()
	fill := ui.Transparent
	if a.list {
		fill = t.Surface
	}
	b := a.libraryButton(c.Key("compose"), "New note", fill).Height(height).Center().Tooltip("New note "+shortcut("N")).
		KeyShortcuts(commandKey(), ui.KeyN).OnClick(a.newNote)
	size := float32(27)
	if a.list {
		size = 22
		b.FillWidth()
	} else {
		b.Width(width).BorderStyle(ui.BorderDashed)
	}
	b.Children(func() { icon(c, plusIcon, size, t.TextMuted) })
}

func (a *App) noteButton(c *ui.Context, e store.Entry) ui.Element {
	t := c.Theme()
	b := a.libraryButton(c.Key(e.Path), e.Path, t.Surface).Description(e.Title()).Tooltip(e.Path)
	b.PopoverMenu(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, ui.PopoverMenuOptions{Panel: menuPanel(t)})
	return b.OnClick(func() { a.report(a.open(e.Path)) })
}

func (a *App) noteMenu(m *ui.Menu, name string) {
	if m.Item("Rename").Chosen() {
		a.form(renameItem, name)
	}
	if m.Item("Delete…").Chosen() {
		a.form(deleteItem, name)
	}
}

func (a *App) more(c *ui.Context, e store.Entry, owner ui.Element) {
	button := a.tool(c, moreIcon, e.Path+" actions")
	if !a.layout.touch && !owner.Hovered() && !owner.FocusWithin() && !button.Hovered() {
		button.Opacity(0)
	}
	button.PopoverMenuButton(func(m *ui.Menu) { a.noteMenu(m, e.Path) }, endMenu(c.Theme()))
}

func (a *App) noteCard(c *ui.Context, e store.Entry, width, height float32, stamp string) {
	if a.palette == theme.Classic {
		a.classicCard(c, e, width, height, stamp)
		return
	}
	excerptColor := a.Scheme().UI.TextMuted
	b := a.noteButton(c, e).Column().Width(width).Height(height).AlignItems(ui.Stretch).Justify(ui.Start).
		Padding(15, 16, 7, 16).Clip()
	b.Children(func() {
		ui.Text(c, e.Title()).Font(theme.ProseFont).FontSize(17).FontWeight(700).LineHeight(1.3).MaxLines(2).Shrink(0)
		if e.Excerpt != "" {
			ui.Text(c, strings.Join(strings.Fields(e.Excerpt), " ")).Font(theme.ProseFont).FontSize(14).
				LineHeight(1.5).TextColor(excerptColor).MaxLines(2).Margin(7, 0, 0, 0).MinHeight(0)
		}
		ui.Spacer(c)
		ui.Row(c).AlignItems(ui.Center).Height(a.layout.target(26)).Shrink(0).Gap(8).Children(func() {
			mono(c, stamp).Shrink(0)
			if detail := a.titleDetail(e); detail != "" {
				mono(c, detail).MinWidth(0)
			}
			ui.Spacer(c)
			a.more(c, e, b)
		})
	})
}

func (a *App) noteRow(c *ui.Context, e store.Entry, height float32, stamp string) {
	excerptColor := a.Scheme().UI.TextMuted
	b := a.noteButton(c, e).FillWidth().Height(height).AlignItems(ui.Center).Padding(0, 8).Gap(10)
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
		a.more(c, e, b)
	})
}
