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
	nav := ui.Row(c.Key("note-nav")).Height(a.layout.target(38)+8).Padding(4, bar.Right+12, 0, bar.Left+8).Gap(3).Shrink(0)
	nav.DrawOver(func(p *ui.Painter, r ui.Rect) {
		page := a.page
		st := &page.state
		if st.Focused() && (a.layout.touch || !page.reading || page.readingVersion != st.Buffer.Version() || page.inputMethod.marked != nil) {
			return
		}
		extent := st.LineTop(st.Buffer.LineCount()) - st.ViewportHeight()
		if st.ViewportHeight() > 0 && extent > 0 && st.ScrollY() > 0 {
			width := r.W * float32(min(1, st.ScrollY()/extent))
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: width, H: 1}, t.Text.Alpha(0.32), 0)
		}
	})
	nav.Children(func() {
		if a.layout.touch && a.page.state.Focused() {
			done := quietButton(c.Key("done"), "Dismiss keyboard").KeepFocus().Height(a.layout.target(28)).MinWidth(a.layout.target(44)).Padding(0, 6)
			done.Children(func() { ui.Text(c, "Done").FontSize(14).FontWeight(600) }).OnClick(func() {
				a.page.inputMethod.UnmarkText()
				a.readingFocus.Focus(c)
			})
		}
		ui.Box(c).Grow(1).FillHeight().DragWindow()
		entry, ok := a.catalog[a.current]
		if !ok {
			entry = store.Entry{Path: a.current}
		}
		name := entry.Title()
		editing := a.layout.touch && a.page.state.Focused()
		room := a.layout.width - bar.Left - bar.Right - 29 - 2*a.layout.target(26)
		if editing {
			room -= a.layout.target(44) + 6
		}
		b := quietButton(c.Key("switch"), "Switch notes").Bind(&a.readingFocus).HasPopup(ui.PopupListBox).Expanded(a.picker).Tooltip(a.current).
			Height(a.layout.target(28)).MinWidth(a.layout.target(28)).MaxWidth(min(a.layout.width*0.55, room)).Padding(0, 8).Gap(5)
		if a.picker {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Text(c, name).FontSize(13).TextColor(t.TextMuted).SingleLine().MinWidth(0)
			icon(c, chevronIcon, 12, t.TextMuted)
		}).OnClick(func() {
			a.picker = !a.picker
			if a.picker {
				a.recent = a.notes("", "", store.ByModified)
			}
		})

		a.tool(c.Key("compose"), composeIcon, "New note").Tooltip("New note "+shortcut("N")).KeyShortcuts(commandKey(), ui.KeyN).OnClick(a.newNote)
		a.tool(c.Key("home"), homeIcon, "Back to library").KeyShortcuts(commandKey(), ui.KeyBackslash).OnClick(a.showHome)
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
			height := min(float32(len(a.recent))*row+float32(groups)*30+12, min(404, max(68, a.layout.height-70)))
			panel.Column().AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Label("Recent notes").Width(min(286, a.layout.width-24)).
				Margin(4, 0).Height(height).Padding(5).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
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
	edge := ui.Box(c.Key("back-edge")).Absolute().Left(0).Top(0).Bottom(0).Width(min(gutter, 24/zoom))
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
