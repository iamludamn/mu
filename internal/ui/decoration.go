package ui

import (
	"sort"

	"github.com/egoist/mygo/ui"
)

type blockRule struct{ first, last, depth int }
type textRule struct {
	start, end int
	under      bool
	rects      map[int][]ui.Rect
}
type documentPaint struct {
	rails, boxes      []blockRule
	marks             []textRule
	ink, border, rail ui.Color
}

func (p *page) drawDocument(painter *ui.Painter, r ui.Rect) {
	st := &p.state
	first, last := st.VisibleLines()
	top := func(line int) float32 { return r.Y + float32(st.LineTop(line)-st.ScrollY()) }
	x := r.X + 8
	for _, b := range p.decoration.boxes {
		if b.last < first || b.first > last {
			continue
		}
		y, end := top(b.first), top(b.last+1)
		painter.Stroke(ui.Rect{X: x, Y: y, W: max(1, r.W-24), H: max(1, end-y)}, p.decoration.border, 6, 1)
	}
	for _, b := range p.decoration.rails {
		if b.last < first || b.first > last {
			continue
		}
		y, end := top(b.first), top(b.last+1)
		painter.Fill(ui.Rect{X: x + float32(b.depth)*16, Y: y + 1, W: 4, H: max(1, end-y-2)}, p.decoration.rail, 2)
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
			for _, rect := range rects {
				y := top(line) + rect.Y + rect.H*0.54
				if s.under {
					y = top(line) + rect.Y + rect.H*0.83
				}
				painter.Line(x+rect.X, y, x+rect.X+rect.W, y, 1, p.decoration.ink)
			}
		}
	}
}
