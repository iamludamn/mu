package ui

import (
	"github.com/egoist/mygo/ui"
	"github.com/iamludamn/mu/internal/store"
	"github.com/iamludamn/mu/internal/theme"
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

func (p *page) drawDocumentBackgrounds(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	text := st.Buffer.Snapshot()
	for _, q := range p.decoration.quotes {
		firstRow, okFirst := st.Rect(text.LineStart(q.first))
		lastRow, okLast := st.Rect(text.LineEnd(q.last))
		if !okFirst || !okLast {
			continue
		}
		top, end := firstRow.Y-quotePaddingY, lastRow.Y+lastRow.H+quotePaddingY
		if end <= 0 || top >= r.H {
			continue
		}
		painter.Fill(ui.Rect{
			X: r.X + readingColumnLeft, Y: r.Y + top + 2,
			W: readingColumnWidth(r.W), H: max(0, end-top-4),
		}, p.decoration.quoteColor, 0)
	}
	if p.showsTitlePlaceholder() {
		if caret, ok := st.Rect(len(store.NewNoteBody)); ok {
			painter.RichText(r.X+caret.X+2, r.Y+caret.Y, max(1, r.W-caret.X-2), ui.Span{
				Text: "Title", Font: theme.ProseFont, Size: theme.HeadingSize[0], Weight: 700,
				Color: p.decoration.ink.Alpha(.32),
			})
		}
	}
	first, last := st.VisibleLines()
	for _, code := range p.decoration.codeBackgrounds {
		line := text.LineOf(code.start)
		if line < first || line > last {
			continue
		}
		row, ok := st.Rect(text.LineStart(line))
		if !ok {
			continue
		}
		for _, rect := range p.inputMethod.lineSelectionRects(line, code.start, code.end) {
			height := min(code.height, rect.H)
			painter.Fill(ui.Rect{
				X: r.X + readingColumnLeft + rect.X, Y: r.Y + row.Y + rect.Y + (rect.H-height)/2,
				W: rect.W, H: height,
			}, p.decoration.codeColor, inlineCodeRadius)
		}
	}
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
		if b.last < first || b.first > last {
			continue
		}
		firstRow, okFirst := st.Rect(text.LineStart(b.first))
		lastRow, okLast := st.Rect(text.LineEnd(b.last))
		if !okFirst || !okLast {
			continue
		}
		y, end := r.Y+firstRow.Y, r.Y+lastRow.Y+lastRow.H
		if b.padded {
			y -= codePaddingY
			end += codePaddingY
		}
		painter.Stroke(ui.Rect{X: x, Y: y, W: readingColumnWidth(r.W), H: max(1, end-y)}, p.decoration.border, 6, 1)
	}
	for i := range p.decoration.marks {
		s := &p.decoration.marks[i]
		a, z := st.Buffer.Pos(s.start).Line, st.Buffer.Pos(s.end).Line
		for line := max(a, first); line <= min(z, last); line++ {
			rects, ok := s.rects[line]
			if p.inputMethod.listLines[line] {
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
