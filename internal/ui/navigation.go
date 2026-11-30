package ui

import (
	"fmt"
	"path"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
)

func dayGroup(at, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !at.Before(today):
		return "今天"
	case !at.Before(today.AddDate(0, 0, -7)):
		return "过去 7 天"
	default:
		return "更早"
	}
}

func relativeTime(at, now time.Time) string {
	d := now.Sub(at)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d 天前", int(d.Hours()/24))
	default:
		return at.In(now.Location()).Format("2006-01-02")
	}
}

func (a *App) noteNav(c *ui.Context) {
	t, bar := c.Theme(), c.TitleBar()
	ui.Row(c.Key("note-nav")).Height(a.layout.target(38)+8).Padding(4, bar.Right+12, 0, bar.Left+8).Gap(3).Shrink(0).Children(func() {
		ui.Box(c).Grow(1).FillHeight().DragWindow()
		name := store.Entry{Path: a.current}.Title()
		b := quietButton(c, "切换笔记").HasPopup(ui.PopupListBox).Expanded(a.picker).Tooltip(a.current).
			Height(a.layout.target(28)).MinWidth(a.layout.target(28)).MaxWidth(a.layout.width*0.55).Padding(0, 8).Gap(5)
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
		a.tool(c, homeIcon, "返回首页").KeyShortcuts(commandKey(), ui.KeyBackslash).OnClick(a.showHome)
		ui.PopoverBase(c.Key("recent-notes"), b, &a.picker, func(panel ui.Element) {
			now := time.Now()
			groups := 0
			for i, e := range a.recent {
				if i == 0 || dayGroup(e.Modified, now) != dayGroup(a.recent[i-1].Modified, now) {
					groups++
				}
			}
			row := a.layout.target(34)
			height := min(float32(len(a.recent))*row+float32(groups)*30+12, min(404, max(68, a.layout.height-70)))
			panel.Column().AttachTo(b, ui.AnchorBottomEnd, ui.AnchorTopEnd).Label("最近笔记").Width(min(286, a.layout.width-24)).
				Margin(4, 0).Height(height).Padding(5).Radius(theme.Radius).Background(t.Background).Border(1, t.Border).Clip()
			ui.List(c, nil, len(a.recent), func(i int) {
				e := a.recent[i]
				group := dayGroup(e.Modified, now)
				if i == 0 || group != dayGroup(a.recent[i-1].Modified, now) {
					h := ui.Row(c).Height(30).Padding(0, 9)
					if i > 0 {
						h.BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
					}
					h.Children(func() { ui.Text(c, group).FontSize(11).TextColor(t.TextMuted) })
				}
				quietButton(c, e.Path).Height(row).FillWidth().Justify(ui.Start).Padding(0, 9).Gap(6).
					AccessSelected(e.Path == a.current).Tooltip(e.Path).Children(func() {
					ui.Text(c, e.Title()).Grow(1).MinWidth(0).FontSize(14).SingleLine()
					if dir := path.Dir(e.Path); a.titleCounts[e.Title()] > 1 && dir != "." {
						mono(c, dir).MaxWidth(88)
					}
					if e.Path == a.current {
						icon(c, checkIcon, 13, t.TextMuted)
					}
				}).OnClick(func() { a.picker = false; a.report(a.open(e.Path)) })
			}).Grow(1).MinHeight(0)
		})
	})
}
