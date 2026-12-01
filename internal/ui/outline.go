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

func (a *App) documentOutline(c *ui.Context) {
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
	left := max(float32(0), (a.layout.width-theme.Measure)/2-hit-16)
	if a.layout.touch {
		left = max(a.outlineEdge(), left)
	}
	top := float32(24)
	if a.layout.width < 600 || a.layout.height < 540 {
		top = 16
	}
	if p.outlineOpen {
		ui.ButtonBase(c.Key("dismiss-outline")).Label("Close outline").Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(ui.Transparent).OnClick(closeOutline)
	}
	rail := ui.Row(c.Key("outline-rail")).Absolute().Top(top).Left(left)
	hovered := !a.layout.touch && rail.Hovered()
	if !hovered {
		p.suppressOutlineHover = false
	}
	expanded := p.outlineOpen || hovered && !p.suppressOutlineHover
	first, _ := p.state.VisibleLines()
	active := sort.Search(len(p.headings), func(i int) bool { return p.headings[i].line > first }) - 1
	rail.AlignItems(ui.Start).Children(func() {
		count := min(8, len(p.headings))
		markerHeight := max(a.layout.target(24), float32(count*10))
		if a.layout.touch {
			markerHeight = max(hit, float32(count*10)+18)
		}
		marker := ui.ButtonBase(c.Key("markers")).Label("Document outline").KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).Size(hit, markerHeight).Shrink(0).Cursor(ui.CursorPointer).Draw(func(paint *ui.Painter, r ui.Rect) {
			for i := 0; i < count; i++ {
				strong := active >= 0 && active*count/len(p.headings) == i
				ink, height := t.Text.Alpha(.40), float32(1)
				if strong {
					ink, height = t.Text.Alpha(.86), 2
				}
				paint.Fill(ui.Rect{X: r.X + (r.W-10)/2, Y: r.Y + 6 + float32(i*10), W: 10, H: height}, ink, 0)
			}
		}).OnClick(func() {
			if p.outlineOpen {
				closeOutline()
			} else {
				p.outlineOpen = true
			}
		})
		if a.layout.touch {
			marker.Justify(ui.End).Column().AlignItems(ui.Center).Children(func() { ui.Text(c, "Outline").FontSize(10).TextColor(t.TextMuted).SingleLine() })
		}
		if !expanded {
			return
		}
		c.OnWindowShortcut(0, ui.KeyEscape, closeOutline)
		panelWidth := float32(208)
		if a.layout.touch {
			panelWidth = 280
		}
		a.outlineTitles(c, active, min(panelWidth, a.layout.width-left-hit-8), top, closeOutline)
	})
}

func (a *App) outlineTitles(c *ui.Context, active int, width, top float32, closeOutline func()) {
	p, t := a.page, c.Theme()
	rowH := a.layout.target(32)
	headerH := float32(0)
	if a.layout.touch {
		headerH = a.layout.target(48)
		rowH = headerH
	}
	height := min(headerH+10+float32(max(1, len(p.headings)))*rowH, min(360, max(rowH, a.layout.height-top-76)))
	ui.Column(c.Key("outline-titles")).Label("Outline headings").Width(width).Height(height).Padding(4).Radius(6).Background(t.Background).Border(1, t.Border).Children(func() {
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
		ui.List(c, nil, len(p.headings), func(i int) {
			h := p.headings[i]
			quietButton(c.Key(h.line), h.title).Height(rowH).FillWidth().Justify(ui.Start).Padding(0, 8, 0, 8+float32(h.level-base)*10).Tooltip(h.title).AccessSelected(i == active).Children(func() {
				label := ui.Text(c, h.title).FontSize(13).SingleLine().MinWidth(0).TextColor(t.TextMuted)
				if i == active {
					label.TextColor(t.Text).FontWeight(650)
				}
			}).OnClick(func() { p.state.ScrollTo(h.line); closeOutline() })
		}).Grow(1).MinHeight(0).Scrollbars(false)
	})
}
