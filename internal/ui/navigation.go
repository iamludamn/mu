package ui

import (
	"math"
	"path"
	"runtime"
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

func hasMacWindowControls(bar ui.TitleBar) bool {
	return (runtime.GOOS == "darwin" || runtime.GOOS == "js" && appleShortcuts()) && bar.Left > 0 && bar.Height > 0
}

func (a *App) noteNav(c *ui.Context, width, sheetLeft, sheetTop, safeRight float32) {
	t, bar := c.Theme(), c.TitleBar()
	scale, bottom := float32(1), float32(0)
	buttonSize := a.layout.target(26)
	height := max(34, buttonSize+8)
	if hasMacWindowControls(bar) {
		scale = 1 / c.Zoom()
		buttonSize *= scale
		height = bar.Height - sheetTop - sheetBorder
		// The native band centers the traffic lights. Mirror the sheet's
		// top inset below the toolbar controls to share that center.
		bottom = sheetTop
	}
	left := max(10*scale, bar.Left-sheetLeft+6*scale)
	right := max(10*scale, bar.Right-safeRight-sheetInset+6*scale)
	nav := ui.Row(c.Key("note-nav")).Height(height).AlignItems(ui.Center).Padding(0, right, bottom, left).Gap(3*scale).Shrink(0).
		BorderWidth(0, 0, sheetBorder, 0).BorderColor(t.Text.Alpha(.05))
	if !a.layout.touch {
		// Keep the title bar interactive above the narrow sidebar's dismissal layer.
		nav.DragWindow().ZIndex(4)
	}
	nav.Children(func() {
		toolButton(c.Key("home"), backIcon, "Back to library", buttonSize, 15*scale).KeyShortcuts(commandKey(), ui.KeyBracketLeft).OnClick(a.showHome)
		ui.Box(c).Grow(1)
		if a.layout.touch && a.diffEventID == "" && a.page.state.Focused() {
			done := quietButton(c.Key("done"), "Dismiss keyboard").KeepFocus().Height(a.layout.target(28)).MinWidth(a.layout.target(44)).Padding(0, 6)
			done.Children(func() { ui.Text(c, "Done").FontSize(14).FontWeight(600) }).OnClick(func() {
				a.page.inputMethod.UnmarkText()
				a.readingFocus.Focus(c)
			})
		}
		page := a.page
		image := linkIcon
		if remaining := time.Until(page.pathCopiedUntil); remaining > 0 {
			image = checkIcon
			c.After(remaining)
		}
		services := c.Services()
		toolButton(c.Key("copy-note-path"), image, "Copy file path", buttonSize, 15*scale).KeepFocus().OnClick(func() {
			if err := a.FinishEditing(); err != nil {
				a.report(err)
				return
			}
			name, err := a.files.NotePath(a.current)
			if err != nil {
				a.report(err)
				return
			}
			services.WriteClipboard(name)
			page.pathCopiedUntil = time.Now().Add(1500 * time.Millisecond)
		})
		entry, ok := a.catalog[a.current]
		if !ok {
			entry = store.Entry{Path: a.current}
		}
		b := ui.ButtonBase(c.Key("switch")).Label("Switch notes").Cursor(ui.CursorPointer).Background(ui.Transparent).Bind(&a.readingFocus).HasPopup(ui.PopupListBox).Expanded(a.picker).
			Height(buttonSize).MinWidth(buttonSize).MaxWidth(max(buttonSize, (width-left-right)*.55)).Padding(0, 4*scale, 0, 8*scale).Gap(4 * scale)
		b.Children(func() {
			ui.Text(c, entry.Title()).FontSize(13 * scale).TextColor(t.TextMuted).SingleLine().MinWidth(0)
			icon(c, chevronIcon, 12*scale, t.TextMuted)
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
			row := a.layout.target(30)
			height := min(float32(1+len(a.recent))*row+13, min(404, max(68, a.layout.height-70)))
			panel.Column().AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Label("Recent notes").Width(min(250, a.layout.width-24)).
				Margin(8, 0).Height(height).Padding(5).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
			quietButton(c.Key("compose"), "New note").Height(row).Shrink(0).FillWidth().Justify(ui.Start).Padding(0, 9).Gap(6).KeyShortcuts(commandKey(), ui.KeyN).Children(func() {
				icon(c, plusIcon, 13, t.TextMuted)
				ui.Text(c, "New note").FontSize(13)
			}).OnClick(func() { a.picker = false; a.newNote() })
			ui.Box(c).Height(1).FillWidth().Shrink(0).Background(t.Border)
			ui.List(c, nil, len(a.recent), func(i int) {
				e := a.recent[i]
				modified := e.Modified.In(now.Location()).Format("2006-01-02 15:04")
				quietButton(c, e.Path).Height(row).FillWidth().Justify(ui.Start).Padding(0, 9).Gap(6).
					AccessSelected(e.Path == a.current).Description(e.Title() + " · " + modified).Children(func() {
					if e.Path == a.current {
						icon(c, checkIcon, 13, t.TextMuted)
					} else {
						ui.Box(c).Width(13).Shrink(0)
					}
					ui.Text(c, e.Title()).Grow(1).MinWidth(0).FontSize(13).SingleLine()
					if detail := a.titleDetail(e); detail != "" {
						mono(c, detail).MaxWidth(88)
					}
					mono(c, dates.menuStamp(e.Modified)).TextAlign(ui.End).Shrink(0)
				}).OnClick(func() { a.picker = false; a.report(a.open(e.Path)) })
			}).Scrollbars(false).Grow(1).MinHeight(0)
		})
		a.collabToggle(c, buttonSize, scale)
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
