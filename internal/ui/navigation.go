package ui

import (
	"math"
	"path"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func (a *App) titleDetail(e store.Entry) string {
	if a.titleCounts[e.Title()] > 1 {
		if strings.TrimSuffix(path.Base(e.Path), path.Ext(e.Path)) != e.Title() {
			return e.Path
		}
		if dir := path.Dir(e.Path); dir != "." {
			return dir
		}
	}
	return ""
}

func (a *App) noteNav(c *ui.Context) {
	t, bar := c.Theme(), c.TitleBar()
	buttonSize := a.layout.target(26)
	nav := ui.Row(c.Key("note-nav")).Height(max(40, buttonSize+8)).Padding(0, bar.Right+12, 0, bar.Left+8).Gap(3).Shrink(0)
	nav.Children(func() {
		a.tool(c.Key("home"), backIcon, "Back to library").KeyShortcuts(commandKey(), ui.KeyBackslash).OnClick(a.showHome)
		ui.Box(c).Grow(1).FillHeight().DragWindow()
		if a.layout.touch && a.page.state.Focused() {
			done := quietButton(c.Key("done"), "Dismiss keyboard").KeepFocus().Height(a.layout.target(28)).MinWidth(a.layout.target(44)).Padding(0, 6)
			done.Children(func() { ui.Text(c, "Done").FontSize(14).FontWeight(600) }).OnClick(func() {
				a.page.inputMethod.UnmarkText()
				a.readingFocus.Focus(c)
			})
		}
		entry, ok := a.catalog[a.current]
		if !ok {
			entry = store.Entry{Path: a.current}
		}
		b := quietButton(c.Key("switch"), "Switch notes").Bind(&a.readingFocus).HasPopup(ui.PopupListBox).Expanded(a.picker).Tooltip(a.current).
			Height(buttonSize).MinWidth(buttonSize).MaxWidth(max(buttonSize, (a.layout.width-bar.Left-bar.Right)*.55)).Padding(0, 4, 0, 8).Gap(4)
		if a.picker {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Text(c, entry.Title()).FontSize(13).TextColor(t.TextMuted).SingleLine().MinWidth(0)
			icon(c, chevronIcon, 12, t.TextMuted)
		}).OnClick(func() {
			a.picker = !a.picker
			if a.picker {
				a.recent = a.notes("", "", store.ByModified)
			}
		})

		ui.PopoverBase(c.Key("recent-notes"), b, &a.picker, func(panel ui.Element) {
			now := time.Now()
			dates := datesAt(now)
			c.After(dates.tomorrow.Sub(now))
			groups := 0
			for i, e := range a.recent {
				if i == 0 || dates.group(e.Modified) != dates.group(a.recent[i-1].Modified) {
					groups++
				}
			}
			row := a.layout.target(34)
			height := min(float32(1+len(a.recent))*row+float32(groups)*30+12, min(404, max(68, a.layout.height-70)))
			panel.Column().AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Label("Recent notes").Width(min(286, a.layout.width-24)).
				Margin(4, 0).Height(height).Padding(5).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
			quietButton(c.Key("compose"), "New note").Height(row).Shrink(0).FillWidth().Justify(ui.Start).Padding(0, 9).Gap(6).KeyShortcuts(commandKey(), ui.KeyN).Children(func() {
				icon(c, plusIcon, 14, t.TextMuted)
				ui.Text(c, "New note").FontSize(14)
			}).OnClick(func() { a.picker = false; a.newNote() })
			ui.List(c, nil, len(a.recent), func(i int) {
				e := a.recent[i]
				group := dates.group(e.Modified)
				if i == 0 || group != dates.group(a.recent[i-1].Modified) {
					h := ui.Row(c).Height(30).Padding(0, 9)
					if i > 0 {
						h.BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
					}
					h.Children(func() { ui.Text(c, group).FontSize(11).TextColor(t.TextMuted) })
				}
				quietButton(c, e.Path).Height(row).FillWidth().Justify(ui.Start).Padding(0, 9).Gap(6).
					AccessSelected(e.Path == a.current).Description(e.Title()).Tooltip(e.Path).Children(func() {
					ui.Text(c, e.Title()).Grow(1).MinWidth(0).FontSize(14).SingleLine()
					if detail := a.titleDetail(e); detail != "" {
						mono(c, detail).MaxWidth(88)
					}
					if e.Path == a.current {
						icon(c, checkIcon, 13, t.TextMuted)
					}
				}).OnClick(func() { a.picker = false; a.report(a.open(e.Path)) })
			}).Scrollbars(false).Grow(1).MinHeight(0)
		})
	})
}

// The writing margin keeps the gesture outside selectable text.
func (a *App) backEdge(c *ui.Context, gutter float32) {
	zoom := zoomFactors[actualSizeIndex+a.zoomStep]
	edge := ui.Box(c.Key("back-edge")).Absolute().Left(0).Top(0).Bottom(0).Width(min(gutter, a.outlineEdge()))
	edge.PointerPosition()
	type swipe struct {
		start  ui.Point
		active bool
	}
	drag := ui.Local(edge, "swipe", func() swipe { return swipe{} })
	edge.HandleInput(func(ev ui.InputEvent) bool {
		dx := (ev.X - drag.start.X) * zoom
		dy := float32(math.Abs(float64(ev.Y-drag.start.Y))) * zoom
		switch ev.Kind {
		case ui.InputPointerDown:
			drag.start = ui.Point{X: ev.X, Y: ev.Y}
			drag.active = ev.Button == 0
			return drag.active
		case ui.InputPointerMove:
			if dy > 12 && dy > dx {
				drag.active = false
			}
		case ui.InputPointerUp:
			back := drag.active && !ev.Canceled && dx >= 64 && dx >= 2*dy
			drag.active = false
			if back {
				a.showHome()
			}
			return back
		}
		return false
	})
}
