package ui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/iamludamn/mu/internal/theme"
)

const slashTableMax = 5

type slashMenu struct {
	open       bool
	start      int
	rows, cols int
}

func (p *page) closeSlash() {
	p.slash = slashMenu{}
}

func (p *page) triggerSlash() {
	if p.cell != nil || p.inputMethod.marked != nil {
		return
	}
	s := p.state.Selection()
	if !s.Empty() && p.inputMethod.marked == nil {
		return
	}
	b := p.state.Buffer.Snapshot()
	if s.Head <= 0 || s.Head > b.Len() {
		return
	}
	slashAt := s.Head - 1
	if b.Slice(slashAt, s.Head) != "/" {
		return
	}
	line := b.LineOf(slashAt)
	if p.inCode(line) {
		return
	}
	lineStart := b.LineStart(line)
	if slashAt > lineStart {
		prev := b.Slice(slashAt-1, slashAt)
		if prev != " " && prev != "\t" {
			return
		}
	}
	p.slash = slashMenu{open: true, start: slashAt, rows: 2, cols: 2}
}

func (p *page) syncSlash() {
	if !p.slash.open {
		return
	}
	if p.cell != nil || !p.state.Focused() {
		p.closeSlash()
		return
	}
	s := p.state.Selection()
	if !s.Empty() {
		p.closeSlash()
		return
	}
	b := p.state.Buffer.Snapshot()
	if p.slash.start < 0 || p.slash.start >= b.Len() || s.Head <= p.slash.start || s.Head > b.Len() {
		p.closeSlash()
		return
	}
	if b.LineOf(p.slash.start) != b.LineOf(s.Head) || b.Slice(p.slash.start, p.slash.start+1) != "/" {
		p.closeSlash()
		return
	}
	if p.inputMethod.marked != nil {
		return
	}
	query := strings.ToLower(b.Slice(p.slash.start+1, s.Head))
	if query == "" {
		return
	}
	if strings.ContainsAny(query, " \t\r\n") ||
		(!strings.HasPrefix("table", query) && !strings.HasPrefix("表格", query)) {
		p.closeSlash()
	}
}

func (a *App) slashKey(ev ui.InputEvent) bool {
	p := a.page
	if !p.slash.open || ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyEscape:
		p.closeSlash()
		return true
	case ui.KeyLeft:
		if p.slash.cols > 1 {
			p.slash.cols--
		}
		return true
	case ui.KeyRight:
		if p.slash.cols < slashTableMax {
			p.slash.cols++
		}
		return true
	case ui.KeyUp:
		if p.slash.rows > 1 {
			p.slash.rows--
		}
		return true
	case ui.KeyDown:
		if p.slash.rows < slashTableMax {
			p.slash.rows++
		}
		return true
	case ui.KeyEnter:
		a.insertTableSize(p.slash.rows, p.slash.cols, p.slash.start, p.state.Selection().Head)
		return true
	}
	return false
}

func (a *App) slashOverlay(c *ui.Context, contentWidth float32) {
	p := a.page
	if !p.slash.open {
		return
	}
	t := c.Theme()
	cr, ok := p.state.Rect(p.slash.start)
	if !ok {
		return
	}
	const (
		cellSize = float32(24)
		gap      = float32(4)
		pad      = float32(10)
		gridW    = slashTableMax*cellSize + (slashTableMax-1)*gap
		panelW   = gridW + 2*pad + 2
		panelH   = gridW + 2*pad + 32
	)
	left := max(0, min(cr.X, contentWidth-panelW))
	top := cr.Y + cr.H + 6
	if viewH := float32(p.state.ViewportHeight()); viewH > 0 && top+panelH > viewH {
		top = max(4, cr.Y-panelH-6)
	}
	end := p.state.Selection().Head
	ui.Column(c.Key("slash-menu")).Absolute().Left(left).Top(top).Width(panelW).ZIndex(20).
		Padding(pad).Gap(8).Radius(theme.Radius).Background(t.Surface).Border(1, t.Border).
		Label("Insert table menu").Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Insert table").FontSize(12).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, fmt.Sprintf("%d × %d", p.slash.rows, p.slash.cols)).FontSize(12).FontWeight(600).TextColor(t.Text)
		})
		ui.Column(c).Gap(gap).Children(func() {
			for r := 1; r <= slashTableMax; r++ {
				ui.Row(c.Key(r)).Gap(gap).Children(func() {
					for col := 1; col <= slashTableMax; col++ {
						btn := ui.ButtonBase(c.Key(col)).KeepFocus().Size(cellSize, cellSize).Radius(3).
							Cursor(ui.CursorPointer).Label(fmt.Sprintf("Insert %dx%d table", r, col))
						if btn.Hovered() {
							p.slash.rows, p.slash.cols = r, col
						}
						active := r <= p.slash.rows && col <= p.slash.cols
						if active {
							btn.Background(t.Accent.Alpha(0.24)).Border(1, t.Accent)
						} else {
							btn.Background(t.Background).Border(1, t.Border)
						}
						btn.OnClick(func() {
							a.insertTableSize(r, col, p.slash.start, end)
						})
					}
				})
			}
		})
	})
}

func markdownTable(rows, cols int) string {
	rows = max(1, min(slashTableMax, rows))
	cols = max(1, min(slashTableMax, cols))
	var b strings.Builder
	writeRow := func(cell string) {
		b.WriteByte('|')
		for range cols {
			b.WriteByte(' ')
			b.WriteString(cell)
			b.WriteString(" |")
		}
		b.WriteByte('\n')
	}
	writeRow("")
	writeRow("---")
	for range rows - 1 {
		writeRow("")
	}
	b.WriteByte('\n')
	return b.String()
}

func (a *App) insertTableSize(rows, cols, replaceStart, replaceEnd int) {
	p := a.page
	p.closeSlash()
	p.inputMethod.UnmarkText()
	st := &p.state
	if replaceStart >= 0 && replaceEnd >= replaceStart && replaceEnd <= st.Buffer.Len() {
		st.Buffer.Edit(editor.Edit{Start: replaceStart, End: replaceEnd})
		st.Select(replaceStart, replaceStart)
	} else if cell := p.cell; cell != nil {
		if g, _, _, ok := p.gridAt(cell.cellPosition); ok {
			end := g.rows[len(g.rows)-1].end
			st.Select(end, end)
		}
	}
	s := st.Selection()
	b := st.Buffer.Snapshot()
	start := ""
	if s.Start() > 0 {
		if b.LineStart(b.LineOf(s.Start())) == s.Start() {
			if s.Start() >= 2 && b.Slice(s.Start()-2, s.Start()) == "\n\n" || s.Start() == 1 && b.Slice(0, 1) == "\n" {
				start = ""
			} else {
				start = "\n"
			}
		} else {
			start = "\n\n"
		}
	}
	text := start + markdownTable(rows, cols)
	st.Insert(text)
	line := st.Buffer.Pos(s.Start() + len(start)).Line
	a.focusEditor = false
	p.editCell(cellPosition{header: line})
}
