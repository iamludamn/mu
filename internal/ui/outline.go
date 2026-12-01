package ui

import (
	"strconv"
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

func (a *App) documentOutline(c *ui.Context) {
	p := a.page
	if !a.dialog.open {
		c.OnWindowShortcut(commandKey()|ui.Shift, ui.KeyO, func() {
			if !c.ShortcutRepeated() {
				a.picker = false
				p.outlineOpen = !p.outlineOpen
			}
		})
	}
	opts := endMenu(c.Theme())
	opts.Open = &p.outlineOpen
	opts.Panel = func(panel ui.Element) {
		panel.Background(c.Theme().Background).Border(1, c.Theme().Border).Radius(theme.Radius).NoShadow()
		panel.Label("Document outline").Width(min(272, a.layout.width-24)).MaxHeight(min(400, a.layout.height-64)).Scrollbars(false)
	}
	opts.Item = func(row ui.Element) { row.MinHeight(a.layout.target(34)) }
	a.tool(c.Key("outline"), outlineIcon, "Document outline").KeyShortcuts(commandKey()|ui.Shift, ui.KeyO).PopoverMenuButton(func(m *ui.Menu) {
		if len(p.headings) == 0 {
			m.Item("No headings").Disabled(true)
			return
		}
		base := 6
		for _, h := range p.headings {
			base = min(base, h.level)
		}
		first, _ := p.state.VisibleLines()
		for i, h := range p.headings {
			active := h.line <= first && (i+1 == len(p.headings) || p.headings[i+1].line > first)
			item := m.Item(h.title).ID(strconv.Itoa(h.line)).Tooltip(h.title)
			item.Content(func(row ui.MenuItemContent) {
				label := ui.Text(row.Context, h.title).Margin(0, 0, 0, float32(h.level-base)*10).TextColor(row.Text).FontSize(13).SingleLine().MinWidth(0)
				if active {
					label.FontWeight(700)
				} else if !row.Highlighted {
					label.TextColor(row.Muted)
				}
			})
			if item.Chosen() {
				p.state.ScrollTo(h.line)
			}
		}
	}, opts)
	if p.outlineOpen {
		a.picker = false
	}
}
