package ui

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type documentHeading struct {
	title       string
	level, line int
}

func (p *page) indexHeadings() {
	p.headings = p.headings[:0]
	for i := 1; i < p.markdown.Len(); i++ {
		block := p.markdown.Block(i)
		if block.Kind != parser.Heading {
			continue
		}
		title := strings.Join(strings.Fields(inlineText(p.markdown.Inlines(i))), " ")
		if title == "" {
			title = "Untitled heading"
		}
		p.headings = append(p.headings, documentHeading{title: title, level: block.Level, line: p.state.Buffer.Pos(block.Start).Line})
	}
}

const outlineToggleLabel = "Toggle outline sidebar"

func (a *App) outlineToggle(c *ui.Context, content viewport) {
	t := c.Theme()
	size := content.target(26)
	fill := ui.Transparent
	if a.sidebarOpen {
		fill = t.SurfacePressed
	}
	buttonWithFill(c.Key("toggle-sidebar"), outlineToggleLabel, fill).
		Attach(ui.AnchorLeft, ui.AnchorLeft).ZIndex(4).Size(min(size, content.noteGutter()), size).
		KeepFocus().Tooltip(outlineToggleLabel+" ("+shortcut("⇧O")+")").
		KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).Expanded(a.sidebarOpen).
		Children(func() { icon(c, outlineIcon, 15, t.TextMuted) }).OnClick(a.toggleSidebar)
}

func (a *App) toggleSidebar() {
	a.sidebarOpen = !a.sidebarOpen
	a.picker = false
}

func (a *App) documentOutline(c *ui.Context, width, progress float32) {
	p, t := a.page, c.Theme()
	first, _ := p.state.VisibleLines()
	active := sort.Search(len(p.headings), func(i int) bool { return p.headings[i].line > first }) - 1
	ui.Column(c.Key("outline-sidebar")).Label("Outline sidebar").
		Absolute().Left(-(1 - progress) * 12).Top(0).Bottom(0).Width(width).
		Opacity(progress).IgnoreInput(!a.sidebarOpen).AccessHidden(!a.sidebarOpen).Children(func() {
		bar := c.TitleBar()
		ui.Box(c).Height(max(28, bar.Height, bar.Bottom)).Shrink(0).DragWindow()
		ui.Text(c, "OUTLINE").FontSize(11).FontWeight(600).TextColor(t.TextMuted).
			Padding(5, 16, 8, 16).Shrink(0)
		a.outlineTitles(c, active)
	})
}

func (a *App) outlineTitles(c *ui.Context, active int) {
	p, t := a.page, c.Theme()
	rowH := a.layout.target(24)
	ui.Column(c.Key("outline-titles")).Label("Outline headings").Grow(1).MinHeight(0).
		Padding(0, 12, 8, 16).Children(func() {
		if len(p.headings) == 0 {
			ui.Text(c, "No headings").FontSize(13).TextColor(t.TextMuted)
			return
		}
		base := 6
		for _, h := range p.headings {
			base = min(base, h.level)
		}
		row := func(i int) {
			h := p.headings[i]
			size, lineH, weight := float32(13), float32(19), 400
			top, bottom, gap := float32(2.5), float32(2.5), float32(0)
			switch h.level {
			case 1:
				size, lineH, weight = 15, 21, 600
				top, bottom = 5, 6
			case 2:
				size, weight = 13.5, 550
				if i > 0 {
					gap = 8
					if p.headings[i-1].level == 1 {
						gap = 2
					}
				}
			}
			left := 10 + float32(max(0, h.level-max(2, base)))*6
			button := ui.ButtonBase(c.Key(h.line)).Label(h.title).Cursor(ui.CursorPointer).
				FillWidth().MinHeight(rowH).Justify(ui.Start).Margin(gap, 0, 0, 0).Padding(top, 8, bottom, left)
			ink := t.TextMuted
			if button.Hovered() || i == active {
				ink = t.Text
			}
			if i == active {
				weight = 650
				button.Current(ui.CurrentLocation).Background(t.Text.Alpha(.06)).Draw(func(paint *ui.Painter, r ui.Rect) {
					paint.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Text, 0)
				})
			}
			if i != active && button.Hovered() {
				button.Background(t.Text.Alpha(.045))
			}
			button.Children(func() {
				ui.Text(c, h.title).FillWidth().MinWidth(0).FontSize(size).LineHeight(lineH / size).FontWeight(weight).TextColor(ink)
			}).OnClick(func() {
				p.scrollTo(h.line)
				if a.layout.slideOver() {
					a.sidebarOpen = false
				}
			})
		}
		drawGuide := func(paint *ui.Painter, r ui.Rect) {
			paint.Fill(ui.Rect{X: r.X, Y: r.Y, W: 1, H: r.H}, t.Text.Alpha(.09), 0)
		}
		ui.List(c, nil, len(p.headings), row).Grow(1).MinHeight(0).Scrollbars(false).Draw(drawGuide)
	})
}
