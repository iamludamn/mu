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

func (a *App) outlineEdge() float32 {
	return 24 / zoomFactors[actualSizeIndex+a.zoomStep]
}

func (a *App) documentOutline(c *ui.Context, measure float32) {
	p, t := a.page, c.Theme()
	closeOutline := func() {
		p.outlineOpen = false
		p.outlineWasHovered = false
		p.suppressOutlineHover = true
	}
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
	const (
		edge         = 8
		proseGap     = 8
		minListWidth = 128
		fadeWidth    = 40
	)
	hit := a.layout.target(24)
	left, preferredWidth := float32(edge), float32(208)
	if a.layout.touch {
		left, preferredWidth = a.outlineEdge(), 280
	}
	// The desktop editor centers the reading column between equal gutters.
	margin := (a.layout.width - measure) / 2
	wide := !a.layout.touch && margin >= edge+hit+minListWidth+proseGap
	width := max(1, min(preferredWidth, a.layout.width-left-hit-fadeWidth))
	if wide {
		width = min(preferredWidth, margin-edge-hit-proseGap)
		left = margin - width - hit - proseGap
	}

	rail := ui.Row(c.Key("outline-rail")).Attach(ui.AnchorLeft, ui.AnchorLeft).Left(left).ZIndex(2)
	hovered := !a.layout.touch && rail.Hovered()
	// A shortcut can open the outline while the pointer is over the prose.
	// Only dismiss on departure once the pointer has entered the open list.
	if p.outlineOpen && !wide && !a.layout.touch && p.outlineWasHovered && !hovered {
		closeOutline()
	}
	p.outlineWasHovered = p.outlineOpen && !wide && hovered
	if p.outlineOpen {
		ui.ButtonBase(c.Key("dismiss-outline")).Label("Close outline").Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(1).Background(ui.Transparent).OnClick(closeOutline)
	}
	if !hovered {
		p.suppressOutlineHover = false
	}
	expanded := p.outlineOpen || hovered && !p.suppressOutlineHover
	// Paint sits below both the dismissal target and the compact hover region.
	// The scrim is full height, while only the rail and list keep hover open.
	if expanded && !wide {
		right := left + hit + width
		ui.Box(c.Key("outline-scrim")).Absolute().Left(0).Top(0).Bottom(0).Width(right + fadeWidth).
			IgnoreInput(true).Draw(func(paint *ui.Painter, r ui.Rect) {
			paint.Fill(ui.Rect{X: r.X, Y: r.Y, W: right, H: r.H}, t.Background, 0)
			paint.FillGradient(ui.Rect{X: r.X + right, Y: r.Y, W: fadeWidth, H: r.H},
				ui.LinearGradient{From: t.Background, To: t.Background.Alpha(0), Angle: 90}, 0)
		})
	}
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
		a.outlineTitles(c, active, width, closeOutline)
	})
}

func (a *App) outlineTitles(c *ui.Context, active int, width float32, closeOutline func()) {
	p, t := a.page, c.Theme()
	rowH := a.layout.target(24)
	headerH := float32(0)
	if a.layout.touch {
		headerH = a.layout.target(48)
	}
	maxRowsHeight := max(rowH, a.layout.height-76-headerH-14)
	ui.Column(c.Key("outline-titles")).Label("Outline headings").Width(width).Shrink(0).Children(func() {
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
			left := 10 + float32(max(0, h.level-max(2, base)))*6
			button := ui.ButtonBase(c.Key(h.line)).Label(h.title).Cursor(ui.CursorPointer).AccessSelected(i == active).
				FillWidth().MinHeight(rowH).Justify(ui.Start).Margin(gap, 0, 0, 0).Padding(top, 8, bottom, left)
			ink := t.TextMuted
			if button.Hovered() || i == active {
				ink = t.Text
			}
			if i == active {
				weight = 650
				button.Draw(func(paint *ui.Painter, r ui.Rect) {
					paint.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, t.Text.Alpha(.86), 0)
				})
			}
			button.Children(func() {
				ui.Text(c, h.title).FillWidth().MinWidth(0).FontSize(size).LineHeight(lineH / size).FontWeight(weight).TextColor(ink)
			}).OnClick(func() { p.scrollTo(h.line); closeOutline() })
		}
		drawGuide := func(paint *ui.Painter, r ui.Rect) {
			paint.Fill(ui.Rect{X: r.X, Y: r.Y, W: 1, H: r.H}, t.Text.Alpha(.11), 0)
		}
		// When even single-line rows exceed the viewport, keep the list virtualized.
		if float32(len(p.headings))*rowH > maxRowsHeight {
			ui.List(c, nil, len(p.headings), row).Height(maxRowsHeight).Scrollbars(false).Draw(drawGuide)
		} else {
			ui.Scroll(c).MaxHeight(maxRowsHeight).Scrollbars(false).Draw(drawGuide).Children(func() {
				for i := range p.headings {
					row(i)
				}
			})
		}
	})
}
