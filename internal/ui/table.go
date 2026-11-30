package ui

import (
	"math"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

type tableCell struct {
	text string
	at   int
}

func (t *typesetter) table(i int) {
	b := t.doc.Block(i)
	n := len(b.Align)
	if n == 0 {
		return
	}
	width := max(1, t.key.width-28)
	colWidth := width / float32(n)
	var rows [][]tableCell
	var lines []int
	for r := range t.doc.Children(i) {
		var row []tableCell
		for j := range t.doc.Children(r) {
			cell := tableCell{inlineText(t.doc.Inlines(j)), t.doc.Block(j).Start}
			col := len(row)
			if col == n {
				break
			}
			row = append(row, cell)
		}
		rows = append(rows, row)
		lines = append(lines, t.text.LineOf(t.doc.Block(r).Start))
	}
	for row, cells := range rows {
		line := lines[row]
		if t.editingLine(line) {
			continue
		}
		header := row == 0
		weight := 400
		if header {
			weight = 700
		}
		h := float32(34)
		for _, v := range cells {
			_, th := t.c.MeasureText(max(1, colWidth-18), ui.Span{Text: v.text, Size: theme.BodySize, Weight: weight, Font: theme.ProseFont})
			h = max(h, th+13)
		}
		t.lines = append(t.lines, editor.LineStyle{Line: line, LineHeight: float32(math.Ceil(float64(h))) / theme.BodySize})
		p := t.page
		t.marks = append(t.marks, editor.Replacement{Start: t.text.LineStart(line), End: t.text.LineEnd(line), Width: width, Interactive: true,
			Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
				e.Row().AlignItems(ui.Stretch).Role(ui.RoleRow).BorderWidth(0, 1, 1, 1).BorderColor(c.Theme().Border)
				if header {
					e.Background(c.Theme().SurfaceHover).Radius(6, 6, 0, 0).BorderWidth(1, 1, 1, 1)
				} else if row == len(rows)-1 {
					e.Radius(0, 0, 6, 6)
				}
				e.Children(func() {
					for j, v := range cells {
						cell := ui.ButtonBase(c).KeepFocus().Width(colWidth).Shrink(0).Padding(4, 8).Justify(ui.Start).Label(v.text).Cursor(ui.CursorText)
						if j > 0 {
							cell.BorderWidth(0, 0, 0, 1).BorderColor(c.Theme().Border)
						}
						cell.Role(ui.RoleCell)
						if header {
							cell.Role(ui.RoleColumnHeader)
						}
						cell.Children(func() {
							s := ui.Text(c, v.text).Font(theme.ProseFont).FontSize(theme.BodySize).FontWeight(weight).FillWidth()
							switch b.Align[j] {
							case parser.AlignCenter:
								s.TextAlign(ui.Center)
							case parser.AlignRight:
								s.TextAlign(ui.End)
							}
						}).OnClick(func() {
							p.inputMethod.UnmarkText()
							p.state.Select(v.at, v.at)
							p.input.Focus(c)
						})
					}
				})
			}})
	}
	t.foldLine(lines[0] + 1)
}
