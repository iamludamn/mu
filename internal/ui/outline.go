package ui

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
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

func (a *App) outlineEdge() float32 {
	return 24 / zoomFactors[actualSizeIndex+a.zoomStep]
}

func (a *App) documentOutline(c *ui.Context, measure float32) {
	p, t := a.page, c.Theme()
	closeOutline := func() { p.outlineOpen = false; p.suppressOutlineHover = true }
	if !a.dialog.open {
		c.OnWindowShortcut(commandKey()|ui.Shift, ui.KeyO, func() {
			if !c.ShortcutRepeated() {
				if p.outlineOpen {
					closeOutline()
				} else {
					a.picker = false
					p.outlineOpen = true
				}
			}
		})
	}
	if a.dialog.open || a.picker || len(p.headings) == 0 && !p.outlineOpen {
		return
	}
	hit := a.layout.target(24)
	left := max(float32(0), (a.layout.width-measure)/2-hit-16)
	if a.layout.touch {
		left = max(a.outlineEdge(), left)
	}
	if p.outlineOpen {
		ui.ButtonBase(c.Key("dismiss-outline")).Label("Close outline").Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(ui.Transparent).OnClick(closeOutline)
	}
	rail := ui.Row(c.Key("outline-rail")).Attach(ui.AnchorLeft, ui.AnchorLeft).Left(left)
	hovered := !a.layout.touch && rail.Hovered()
	if !hovered {
		p.suppressOutlineHover = false
	}
	expanded := p.outlineOpen || hovered && !p.suppressOutlineHover
	first, _ := p.state.VisibleLines()
	active := sort.Search(len(p.headings), func(i int) bool { return p.headings[i].line > first }) - 1
	rail.AlignItems(ui.Center).Children(func() {
		count := min(8, len(p.headings))
		markerHeight := max(a.layout.target(24), float32(count*10))
		if a.layout.touch {
			markerHeight = max(hit, float32(count*10)+18)
		}
		ui.ButtonBase(c.Key("markers")).Label("Document outline").KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).Size(hit, markerHeight).Shrink(0).Cursor(ui.CursorPointer).Draw(func(paint *ui.Painter, r ui.Rect) {
			firstY := r.Y + (r.H-float32(count-1)*10-2)/2
			for i := 0; i < count; i++ {
				strong := active >= 0 && active*count/len(p.headings) == i
				ink, height := t.Text.Alpha(.40), float32(1)
				if strong {
					ink, height = t.Text.Alpha(.86), 2
				}
				paint.Fill(ui.Rect{X: r.X + (r.W-10)/2, Y: firstY + float32(i*10), W: 10, H: height}, ink, 0)
			}
		}).OnClick(func() {
			if p.outlineOpen {
				closeOutline()
			} else {
				p.outlineOpen = true
			}
		})
		if !expanded {
			return
		}
		c.OnWindowShortcut(0, ui.KeyEscape, closeOutline)
		panelWidth := float32(208)
		if a.layout.touch {
			panelWidth = 280
		}
		a.outlineTitles(c, active, min(panelWidth, a.layout.width-left-hit-8), closeOutline)
	})
}

func (a *App) outlineTitles(c *ui.Context, active int, width float32, closeOutline func()) {
	p, t := a.page, c.Theme()
	rowH := a.layout.target(24)
	headerH := float32(0)
	if a.layout.touch {
		headerH = a.layout.target(48)
	}
	surface, border := t.Background, t.Border
	if t == theme.Paper.Light.UI {
		surface, border = ui.Hex("#FAF8F4"), ui.Hex("#DFDCD4")
	}
	maxRowsHeight := max(rowH, a.layout.height-76-headerH-14)
	ui.Column(c.Key("outline-titles")).Label("Outline headings").Width(width).Padding(6, 4).Radius(6).Background(surface).Border(1, border).Children(func() {
		if a.layout.touch {
			ui.Row(c).Height(headerH).Shrink(0).Padding(0, 4, 0, 10).Children(func() {
				ui.Text(c, "Outline").FontWeight(650).Grow(1)
				a.tool(c.Key("close-outline"), closeIcon, "Dismiss outline").OnClick(closeOutline)
			})
		}
		if len(p.headings) == 0 {
			ui.Text(c, "No headings").TextColor(t.TextMuted).Padding(6)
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
			left := 8 + float32(max(0, h.level-max(2, base)))*6
			button := ui.ButtonBase(c.Key(h.line)).Label(h.title).Cursor(ui.CursorPointer).AccessSelected(i == active).
				FillWidth().MinHeight(rowH).Justify(ui.Start).Margin(gap, 0, 0, 0).Padding(top, 8, bottom, left)
			ink := t.TextMuted
			if button.Hovered() || i == active {
				ink = t.Text
			}
			if i == active {
				weight = 650
			}
			button.Children(func() {
				ui.Text(c, h.title).FillWidth().MinWidth(0).FontSize(size).LineHeight(lineH / size).FontWeight(weight).TextColor(ink)
			}).OnClick(func() { p.state.ScrollTo(h.line); closeOutline() })
		}
		// When even single-line rows exceed the viewport, keep the list virtualized.
		if float32(len(p.headings))*rowH > maxRowsHeight {
			ui.List(c, nil, len(p.headings), row).Height(maxRowsHeight).Scrollbars(false)
		} else {
			ui.Scroll(c).MaxHeight(maxRowsHeight).Scrollbars(false).Children(func() {
				for i := range p.headings {
					row(i)
				}
			})
		}
	})
}
