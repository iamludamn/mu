package ui

import (
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type documentHeading struct {
	title       string
	level, line int
}

func (p *page) indexHeadings() {
	p.headings = p.headings[:0]
	if p.showsTitlePlaceholder() {
		return
	}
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

func (p *page) activeHeading() int {
	first, _ := p.state.VisibleLines()
	return sort.Search(len(p.headings), func(i int) bool { return p.headings[i].line > first }) - 1
}

func (a *App) outlineToggle(c *ui.Context, content viewport) {
	const (
		tickWidth = 10
		tickGap   = 10
		maxTicks  = 8
	)
	p, t := a.page, c.Theme()
	count := max(1, min(maxTicks, len(p.headings)))
	size := content.target(26)
	button := ui.ButtonBase(c.Key("toggle-sidebar")).Label(outlineToggleLabel).Cursor(ui.CursorPointer).
		Attach(ui.AnchorLeft, ui.AnchorLeft).ZIndex(4).Size(min(size, content.noteGutter()), max(size, float32(count*tickGap))).
		KeepFocus().Tooltip(outlineToggleLabel+" ("+shortcut("⇧O")+")").
		KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).Expanded(a.sidebarOpen)
	target := float32(0)
	if button.Hovered() {
		target = 1
	}
	hover := button.AnimateTo("hover", target, ui.Animation{Duration: 150 * time.Millisecond})
	width := tickWidth + 4*hover
	button.Draw(func(paint *ui.Painter, r ui.Rect) {
		activeTick := -1
		if active := p.activeHeading(); active >= 0 {
			activeTick = active * count / len(p.headings)
		}
		centerY := r.Y + (r.H-float32((count-1)*tickGap))/2
		for i := range count {
			ink, height := t.Text.Alpha(.40+.14*hover), float32(1)
			if i == activeTick {
				ink, height = t.Text.Alpha(.86+.10*hover), 2
			}
			paint.Fill(ui.Rect{
				X: r.X + (r.W-width)/2, Y: centerY + float32(i*tickGap) - height/2,
				W: width, H: height,
			}, ink, 0)
		}
	}).OnClick(a.toggleSidebar)
}

func (a *App) toggleSidebar() {
	a.sidebarOpen = !a.sidebarOpen
	if a.sidebarOpen {
		a.setCollabOpen(false)
	}
	if p := a.page; a.sidebarOpen && p != nil {
		active := p.activeHeading()
		if len(p.headings) > 0 && p.headings[0].level == 1 {
			active--
		}
		if active >= 0 {
			p.outlineScroll.ScrollIntoView(active)
		}
	}
	a.picker = false
}

func (a *App) documentOutline(c *ui.Context, width, progress float32) {
	p, t := a.page, c.Theme()
	ui.Column(c.Key("outline-sidebar")).Label("Outline sidebar").
		Absolute().Left(-(1 - progress) * 12).Top(0).Bottom(0).Width(width).
		Opacity(progress).IgnoreInput(!a.sidebarOpen).AccessHidden(!a.sidebarOpen).Children(func() {
		bar := c.TitleBar()
		ui.Box(c).Height(max(28, bar.Height, bar.Bottom)).Shrink(0).DragWindow()
		ui.Text(c, "OUTLINE").FontSize(10).FontWeight(600).TextColor(ui.Hex("#686868")).
			Padding(2, 16, 8, 16).Shrink(0)

		active := p.activeHeading()
		start := 0
		if len(p.headings) > 0 && p.headings[0].level == 1 {
			start = 1
			button := a.outlineButton(c, p.headings[0]).FillWidth().Shrink(0).
				Height(a.layout.target(26)).Margin(0, 8, 0, 8).Padding(0, 8, 0, 8)
			a.outlineLabel(c, button, p.headings[0].title, active == 0, 12.5, 600, ui.Hex("#2B2B2B"))
			ui.Box(c).Height(1).Shrink(0).Background(t.Text.Alpha(.06)).Margin(4, 16, 8, 16)
		}
		if start == 0 || start < len(p.headings) {
			a.outlineTitles(c, p.headings[start:], active-start)
		}
	})
}

func (a *App) outlineTitles(c *ui.Context, headings []documentHeading, active int) {
	t := c.Theme()
	rowH := a.layout.target(26)
	treeBase := 6
	for _, h := range headings {
		treeBase = min(treeBase, h.level)
	}
	treeBase = max(2, treeBase)
	ui.Column(c.Key("outline-titles")).Label("Outline headings").Grow(1).MinHeight(0).
		Padding(0, 8, 12, 8).Children(func() {
		if len(headings) == 0 {
			ui.Text(c, "No headings").FontSize(12).TextColor(t.TextMuted).Padding(0, 8, 0, 8)
			return
		}
		ui.List(c, &a.page.outlineScroll, len(headings), func(i int) {
			h := headings[i]
			left, size, weight := float32(8), float32(12.5), 500
			ink, gap := ui.Hex("#2B2B2B"), float32(10)
			switch max(0, h.level-treeBase) {
			case 0:
			case 1:
				left, size, weight, ink, gap = 20, 12, 400, ui.Hex("#555555"), 1
			case 2:
				left, size, weight, ink, gap = 32, 12, 400, ui.Hex("#646464"), 1
			default:
				left, size, weight, ink, gap = 42, 11.5, 400, ui.Hex("#686868"), 1
			}
			if i == 0 {
				gap = 0
			}
			button := a.outlineButton(c, h).FillWidth().Height(rowH).
				Margin(gap, 0, 0, 0).Padding(0, 8, 0, left)
			if i == active {
				weight = 600
				button.Draw(func(paint *ui.Painter, r ui.Rect) {
					paint.Fill(ui.Rect{X: r.X + 1, Y: r.Y + (r.H-12)/2, W: 2, H: 12}, t.Text.Alpha(.75), 1)
				})
			}
			a.outlineLabel(c, button, h.title, i == active, size, weight, ink)
		}).Grow(1).MinHeight(0).Scrollbars(false)
	})
}

func (a *App) outlineButton(c *ui.Context, h documentHeading) ui.Element {
	return ui.ButtonBase(c.Key(h.line)).Label(h.title).Cursor(ui.CursorPointer).
		Tooltip(h.title).Justify(ui.Start).AlignItems(ui.Center).OnClick(func() {
		a.page.scrollTo(h.line)
		if a.layout.slideOver() {
			a.sidebarOpen = false
		}
	})
}

func (a *App) outlineLabel(c *ui.Context, button ui.Element, title string, active bool, size float32, weight int, ink ui.Color) {
	t := c.Theme()
	fill := ui.Transparent
	if active {
		button.Current(ui.CurrentLocation)
		ink = t.Text
	}
	if button.Hovered() {
		ink, fill = t.Text, t.Text.Alpha(.045)
	}
	button.Radius(t.Radius).
		Background(button.AnimateColor("hover", fill, ui.Animation{Duration: 140 * time.Millisecond})).
		Children(func() {
			ui.Text(c, title).FillWidth().MinWidth(0).SingleLine().FontSize(size).FontWeight(weight).TextColor(ink)
		})
}
