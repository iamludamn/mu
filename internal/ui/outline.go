package ui

import (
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

const outlineWidth = 212

func (a *App) outlineButton(c *ui.Context) {
	p := a.page
	toggle := func() { a.picker = false; p.outlineOpen = !p.outlineOpen }
	if !a.dialog.open {
		c.OnWindowShortcut(commandKey()|ui.Shift, ui.KeyO, func() {
			if !c.ShortcutRepeated() {
				toggle()
			}
		})
		if p.outlineOpen && !a.picker {
			c.OnWindowShortcut(0, ui.KeyEscape, func() { p.outlineOpen = false })
		}
	}
	a.tool(c.Key("outline"), outlineIcon, "Document outline").Expanded(p.outlineOpen).KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).OnClick(toggle)
}

func (a *App) outlinePanel(c *ui.Context, compact bool) {
	p, t := a.page, c.Theme()
	panel := ui.Column(c.Key("outline-panel")).Label("Outline sidebar").Width(min(outlineWidth, a.layout.width)).FillHeight().Shrink(0).Padding(8).Background(t.Background).BorderWidth(0, 1, 0, 0).BorderColor(t.Border)
	if compact {
		panel.Absolute().Top(0).Bottom(0).Left(0)
	}
	panel.Children(func() {
		ui.Text(c, "Outline").FontSize(13).FontWeight(650).Padding(10, 8)
		if len(p.headings) == 0 {
			ui.Text(c, "No headings").TextColor(t.TextMuted).Padding(8)
			return
		}
		base := 6
		for _, h := range p.headings {
			base = min(base, h.level)
		}
		first, _ := p.state.VisibleLines()
		ui.List(c, nil, len(p.headings), func(i int) {
			h := p.headings[i]
			active := h.line <= first && (i+1 == len(p.headings) || p.headings[i+1].line > first)
			b := quietButton(c.Key(h.line), h.title).Height(a.layout.target(32)).FillWidth().Justify(ui.Start).Padding(0, 8, 0, 8+float32(h.level-base)*10).Tooltip(h.title).AccessSelected(active)
			if active {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() { ui.Text(c, h.title).FontSize(13).SingleLine().MinWidth(0) }).OnClick(func() {
				p.state.ScrollTo(h.line)
				if compact {
					p.outlineOpen = false
				}
			})
		}).Grow(1).MinHeight(0).Scrollbars(false)
	})
}
