package ui

import (
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
	"slices"
)

const readingColumnLeft = 8

func readingColumnWidth(width float32) float32 {
	return max(1, width-readingColumnLeft-16)
}

const codePaddingY = 12

type blockRule struct {
	first, last int
	padded      bool
}
type textRule struct {
	start, end int
	under      bool
	rects      map[int][]ui.Rect
}
type codePill struct{ start, end int }

type codeBackground struct {
	start, end int
	height     float32
}

type listMarker struct {
	start   int
	indent  float32
	text    string
	font    ui.Font
	editing bool
}

type documentPaint struct {
	listMarkers           []listMarker
	markerInk             ui.Color
	boxes                 []blockRule
	quotes                []blockRule
	marks                 []textRule
	codePills             []codePill
	codeBackgrounds       []codeBackground
	ink, border           ui.Color
	quoteColor, codeColor ui.Color
}

type paintedRange struct {
	rect   ui.Rect
	color  ui.Color
	radius float32
}

type documentBackgroundGeometry struct {
	scroll float64
	title  ui.Rect
	ranges []paintedRange
}

func (p *page) hasDocumentBackgrounds() bool {
	return len(p.decoration.codeBackgrounds) > 0 || len(p.quoteHighlights) > 0 || p.showsTitlePlaceholder()
}

func (p *page) backgroundGeometry(first, last int, reuse []paintedRange) documentBackgroundGeometry {
	st := &p.state
	text := st.Buffer.Snapshot()
	g := documentBackgroundGeometry{scroll: st.ScrollY(), ranges: reuse[:0]}
	if p.showsTitlePlaceholder() {
		g.title, _ = st.Rect(len(store.NewNoteBody))
	}
	add := func(start, end int, height, radius float32, color ui.Color) {
		line := text.LineOf(start)
		if line < first || line > last {
			return
		}
		row, ok := st.Rect(text.LineStart(line))
		if !ok {
			return
		}
		for _, rect := range p.inputMethod.lineSelectionRects(line, start, end) {
			rect.X += readingColumnLeft
			rect.Y += row.Y
			if height > 0 && height < rect.H {
				rect.Y += (rect.H - height) / 2
				rect.H = height
			}
			g.ranges = append(g.ranges, paintedRange{rect, color, radius})
		}
	}
	for _, code := range p.decoration.codeBackgrounds {
		add(code.start, code.end, code.height, inlineCodeRadius, p.decoration.codeColor)
	}
	for _, bg := range p.quoteHighlights {
		add(bg.Start, bg.End, 0, 0, bg.Color)
	}
	return g
}

func (p *page) drawDocumentBackgrounds(painter *ui.Painter, r ui.Rect) {
	in := p.inputMethod
	scroll := p.state.ScrollY()
	g := p.backgroundGeometry(in.lineAt(scroll), in.lineAt(scroll+float64(r.H)), p.paintedBackground.ranges)
	p.paintedBackground = g
	if caret := g.title; caret.H > 0 {
		painter.RichText(r.X+caret.X+2, r.Y+caret.Y, max(1, r.W-caret.X-2), ui.Span{
			Text: "Title", Font: theme.ProseFont, Size: theme.HeadingSize[0], Weight: 700,
			Color: p.decoration.ink.Alpha(.32),
		})
	}
	for _, bg := range g.ranges {
		rect := bg.rect
		rect.X += r.X
		rect.Y += r.Y
		painter.Fill(rect, bg.color, bg.radius)
	}
}

// When a block crosses a viewport edge its boundary is clipped. Measuring
// the real endpoint there can change the positions of rows already painted.
func (p *page) visibleBlockEdges(block blockRule, first, last int, height, padding float32) (top, bottom float32, ok bool) {
	if block.last < first || block.first > last {
		return 0, 0, false
	}
	st := &p.state
	text := st.Buffer.Snapshot()
	top, bottom = -8, height+8
	if block.first >= first {
		row, ok := st.Rect(text.LineStart(block.first))
		if !ok {
			return 0, 0, false
		}
		top = row.Y - padding
	}
	if block.last <= last {
		row, ok := st.Rect(text.LineEnd(block.last))
		if !ok {
			return 0, 0, false
		}
		bottom = row.Y + row.H + padding
	}
	return top, bottom, bottom > 0 && top < height
}

func (p *page) showsTitlePlaceholder() bool {
	snapshot := p.state.Buffer.Snapshot()
	return p.inputMethod.marked == nil && snapshot.LineCount() == 1 && snapshot.Line(0) == store.NewNoteBody
}

func (p *page) drawDocument(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	first, last := st.VisibleLines()
	text := st.Buffer.Snapshot()
	x := r.X + readingColumnLeft
	if p.hasDocumentBackgrounds() {
		// The editor can reveal the caret or refine row heights while painting.
		// Refresh the underlays on the next frame if their geometry changed.
		g := p.backgroundGeometry(first, last, p.currentBackgroundRects)
		p.currentBackgroundRects = g.ranges
		if painted := p.paintedBackground; g.scroll != painted.scroll || g.title != painted.title || !slices.Equal(g.ranges, painted.ranges) {
			painter.AnimationFrame()
		}
	}
	for _, quote := range p.decoration.quotes {
		if top, bottom, ok := p.visibleBlockEdges(quote, first, last, r.H, quotePaddingY); ok {
			painter.Fill(ui.Rect{X: x, Y: r.Y + top + 2, W: readingColumnWidth(r.W), H: max(0, bottom-top-4)}, p.decoration.quoteColor, 0)
		}
	}
	for _, mark := range p.decoration.listMarkers {
		line := text.LineOf(mark.start)
		if line < first || line > last {
			continue
		}
		if row, ok := st.Rect(mark.start); ok {
			color := p.decoration.markerInk
			if mark.editing {
				color = p.decoration.ink
			}
			font := mark.font
			font.LineHeight = row.H / font.Size
			layout := ui.ShapeText(mark.text, font, 0)
			painter.TextLayout(layout, r.X+row.X+mark.indent, r.Y+row.Y, color)
		}
	}
	if m := p.inputMethod.marked; m != nil && m.Start != m.End {
		start, end := p.inputMethod.bytes(*m)
		for line := max(first, text.LineOf(start)); line <= min(last, text.LineOf(end)); line++ {
			row, ok := st.Rect(text.LineStart(line))
			if !ok {
				continue
			}
			for _, rect := range p.inputMethod.lineSelectionRects(line, start, end) {
				y := r.Y + row.Y + rect.Y + rect.H*.9
				painter.Line(x+rect.X, y, x+rect.X+rect.W, y, 1, p.decoration.ink.Alpha(.55))
			}
		}
	}
	for _, b := range p.decoration.boxes {
		var padding float32
		if b.padded {
			padding = codePaddingY
		}
		if top, bottom, ok := p.visibleBlockEdges(b, first, last, r.H, padding); ok {
			painter.Stroke(ui.Rect{X: x, Y: r.Y + top, W: readingColumnWidth(r.W), H: max(1, bottom-top)}, p.decoration.border, 6, 1)
		}
	}
	for i := range p.decoration.marks {
		s := &p.decoration.marks[i]
		a, z := st.Buffer.Pos(s.start).Line, st.Buffer.Pos(s.end).Line
		for line := max(a, first); line <= min(z, last); line++ {
			rects, ok := s.rects[line]
			if p.inputMethod.usesEditorRows(line) {
				rects = p.inputMethod.lineSelectionRects(line, s.start, s.end)
			} else if !ok {
				if s.rects == nil {
					s.rects = make(map[int][]ui.Rect)
				}
				rects = p.inputMethod.lineSelectionRects(line, s.start, s.end)
				s.rects[line] = rects
			}
			row, ok := st.Rect(text.LineStart(line))
			if !ok {
				continue
			}
			for _, rect := range rects {
				y := r.Y + row.Y + rect.Y + rect.H*0.54
				if s.under {
					y = r.Y + row.Y + rect.Y + rect.H*0.83
				}
				painter.Line(x+rect.X, y, x+rect.X+rect.W, y, 1, p.decoration.ink)
			}
		}
	}
}
