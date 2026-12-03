package ui

import (
	"sort"

	"github.com/egoist/mygo/ui"
)

type blockRule struct{ first, last int }
type quoteRule struct {
	blockRule
	top, end float64
}
type textRule struct {
	start, end int
	under      bool
	rects      map[int][]ui.Rect
}
type documentPaint struct {
	boxes                   []blockRule
	quotes                  []quoteRule
	marks                   []textRule
	ink, border, quoteColor ui.Color
}

func (p *page) drawQuoteBackgrounds(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	scroll := st.ScrollY()
	for i := range p.decoration.quotes {
		q := &p.decoration.quotes[i]
		q.top, q.end = st.LineTop(q.first)-scroll, st.LineTop(q.last+1)-scroll
		if q.end <= 0 || q.top >= float64(r.H) {
			continue
		}
		painter.Fill(ui.Rect{
			X: r.X + 8, Y: r.Y + float32(q.top) + 2,
			W: max(0, r.W-8), H: max(0, float32(q.end-q.top)-4),
		}, p.decoration.quoteColor, inlineCodeRadius)
	}
}

func (p *page) drawDocument(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	first, last := st.VisibleLines()
	for _, q := range p.decoration.quotes {
		if q.last >= first && q.first <= last && (q.top != st.LineTop(q.first)-st.ScrollY() || q.end != st.LineTop(q.last+1)-st.ScrollY()) {
			// The editor can resolve wrapped row heights after its backdrop was drawn.
			painter.AnimationFrame()
			break
		}
	}

	text := st.Buffer.Snapshot()
	x := r.X + 8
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
		painter.Stroke(ui.Rect{X: x, Y: y, W: max(1, r.W-24), H: max(1, end-y)}, p.decoration.border, 6, 1)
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
