package ui

import (
	"sort"

	"github.com/egoist/mygo/ui"
)

const readingColumnLeft = 8

func readingColumnWidth(width float32) float32 {
	return max(1, width-readingColumnLeft-16)
}

type blockRule struct{ first, last int }
type textRule struct {
	start, end int
	under      bool
	rects      map[int][]ui.Rect
}
type documentPaint struct {
	boxes                   []blockRule
	quotes                  []blockRule
	marks                   []textRule
	ink, border, quoteColor ui.Color
}

func (p *page) drawQuoteBackgrounds(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	scroll := st.ScrollY()
	for _, q := range p.decoration.quotes {
		top, end := st.LineTop(q.first)-scroll, st.LineTop(q.last+1)-scroll
		if end <= 0 || top >= float64(r.H) {
			continue
		}
		painter.Fill(ui.Rect{
			X: r.X + readingColumnLeft, Y: r.Y + float32(top) + 2,
			W: readingColumnWidth(r.W), H: max(0, float32(end-top)-4),
		}, p.decoration.quoteColor, 0)
	}
}

func (p *page) drawDocument(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	first, last := st.VisibleLines()
	text := st.Buffer.Snapshot()
	x := r.X + readingColumnLeft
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
		painter.Stroke(ui.Rect{X: x, Y: y, W: readingColumnWidth(r.W), H: max(1, end-y)}, p.decoration.border, 6, 1)
	}
	for i := range p.decoration.marks {
		s := &p.decoration.marks[i]
		a, z := st.Buffer.Pos(s.start).Line, st.Buffer.Pos(s.end).Line
		for line := max(a, first); line <= min(z, last); line++ {
			rects, ok := s.rects[line]
			if !ok {
				if s.rects == nil {
					s.rects = make(map[int][]ui.Rect)
				}
				layout, m := p.inputMethod.lineGeometry(line)
				lo, hi := sort.SearchInts(m, s.start), min(len(m)-1, sort.SearchInts(m, s.end))
				if lo < hi {
					rects = layout.SelectionRects(ui.TextInputRange{Start: lo, End: hi})
				}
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
