package ui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Coordinates are relative to the table, so typing in an earlier cell does
// not invalidate the destination of a Tab or a row/column command.
type cellPosition struct{ header, row, col int }

type cellInput struct {
	cellPosition
	text, saved      string
	start, end       int
	prefix, suffix   string
	focus            bool
	focusCaret       int
	cancelIME        bool
	version          uint64
	styles           []inlineStyle
	paste, pasteDest string
	pasteLiteral     bool
	composeSeen      bool
	composeKeyUp     bool
	composing        bool
	silentChange     bool
	skipSpacing      bool
	spacingCaret     int
}

type gridRow struct {
	start, end int
	fields     []string
}

type editableTable struct {
	rows    []gridRow // includes the Markdown alignment row at index 1
	cols    int
	inlines []parser.Inline
}

// Split only unescaped pipes. Keep all fields, including surplus fields that
// GFM omits from the rendered row, when inserting a column.
func rowFields(raw string) []string {
	raw = strings.Trim(raw, " \t")
	raw = strings.TrimPrefix(raw, "|")
	var fields []string
	start, slashes := 0, 0
	for i, c := range raw {
		if c == '|' && slashes%2 == 0 {
			fields = append(fields, strings.Trim(raw[start:i], " \t"))
			start = i + 1
		}
		if c == '\\' {
			slashes++
		} else {
			slashes = 0
		}
	}
	if start < len(raw) {
		fields = append(fields, strings.Trim(raw[start:], " \t"))
	}
	return fields
}

func (p *page) gridAt(pos cellPosition) (editableTable, int, int, bool) {
	b := p.state.Buffer.Snapshot()
	p.markdown.Set(b.String())
	d := p.markdown
	for i := 1; i < d.Len(); i++ {
		block := d.Block(i)
		if block.Kind != parser.Table || b.LineOf(block.Start) != pos.header {
			continue
		}
		g := editableTable{cols: len(block.Align)}
		if pos.col < 0 || pos.col >= g.cols {
			break
		}
		start, end := -1, -1
		add := func(at int) {
			z := b.LineEnd(b.LineOf(at))
			g.rows = append(g.rows, gridRow{at, z, rowFields(b.Slice(at, z))})
		}
		n := 0
		for row := range d.Children(i) {
			r := d.Block(row)
			add(r.Start)
			if n == pos.row {
				cell := d.Block(row + 1 + pos.col)
				start, end = cell.Start, cell.End
				g.inlines = d.Inlines(row + 1 + pos.col)
			}
			if n == 0 {
				line := pos.header + 1
				raw := b.Line(line)
				add(b.LineEnd(line) - len(strings.TrimLeft(raw, " >\t")))
			}
			n++
		}
		return g, start, end, start >= 0
	}
	return editableTable{}, 0, 0, false
}

func physicalRow(row int) int {
	if row > 0 {
		return row + 1
	}
	return 0
}

// Translate only the escapes belonging to table separators. Other inline
// Markdown (links, emphasis, code and their escapes) stays editable verbatim.
func cellPipes(s string, encode bool) string {
	var b strings.Builder
	slashes := 0
	for _, c := range s {
		if c == '\\' {
			slashes++
			continue
		}
		if c == '|' {
			if encode {
				slashes = slashes*2 + 1
			} else {
				slashes /= 2
			}
		}
		b.WriteString(strings.Repeat("\\", slashes))
		b.WriteRune(c)
		slashes = 0
	}
	b.WriteString(strings.Repeat("\\", slashes))
	return b.String()
}

func cellBreak(tag string) bool {
	switch strings.ToLower(tag) {
	case "<br>", "<br/>", "<br />":
		return true
	}
	return false
}

var cellNewlines = strings.NewReplacer("\r\n", "<br>", "\n", "<br>", "\r", "<br>")

func decodeCell(raw string, offset int, in []parser.Inline) string {
	var text strings.Builder
	from := 0
	for _, node := range in {
		if node.Kind == parser.HTML && cellBreak(node.Text) {
			text.WriteString(raw[from : node.Start-offset])
			text.WriteByte('\n')
			from = node.End - offset
		}
	}
	text.WriteString(raw[from:])
	return cellPipes(text.String(), false)
}

func (p *page) applyCellPaste(field *cellInput, in ui.Element) {
	if field.paste == "" {
		return
	}
	clipboard := field.paste
	field.paste = ""
	start, end := in.TextSelection()
	raw := field.text
	runes := []rune(raw)
	a, z := len(string(runes[:start])), len(string(runes[:end]))
	label := raw[a:z]
	if !field.composing &&
		strings.TrimSpace(label) != "" && !strings.ContainsAny(label, "\r\n") &&
		(a == 0 || !strings.ContainsAny(raw[a-1:a], "!\\")) {
		// Parse the text in a cell so pipes, code, and existing links have
		// the same meaning they do in the saved table.
		const prefix = "| Header |\n| --- |\n| "
		doc := parser.New(parser.GFM)
		doc.Set(prefix + cellNewlines.Replace(cellPipes(raw, true)) + " |")
		startByte := len(prefix) + len(cellNewlines.Replace(cellPipes(raw[:a], true)))
		endByte := len(prefix) + len(cellNewlines.Replace(cellPipes(raw[:z], true)))
		for i := doc.Len() - 1; i > 0; i-- {
			if doc.Block(i).Kind == parser.TableCell {
				if linkableInline(doc.Inlines(i), startByte, endByte) {
					clipboard = "[" + linkLabel(label) + "](" + field.pasteDest + ")"
				}
				break
			}
		}
	}
	in.ReplaceText(start, end, clipboard)
	p.writeCell(field, field.text)
}

func (p *page) editCell(pos cellPosition) {
	p.inputMethod.UnmarkText()
	g, a, z, ok := p.gridAt(pos)
	if !ok {
		return
	}
	b := p.state.Buffer
	row := g.rows[physicalRow(pos.row)]
	raw := strings.Trim(b.Slice(row.start, row.end), " \t")
	if a == z && pos.col < len(row.fields) && a-row.start >= 2 && b.Slice(a-2, a) == "  " {
		// The parser places a blank cell at the right rule. Keep one padding
		// space on each side when the user fills a freshly inserted cell.
		a--
		z--
	}
	field := &cellInput{cellPosition: pos, start: a, end: z, text: decodeCell(b.Slice(a, z), a, g.inlines), focus: true, version: b.Version()}
	field.saved = field.text
	hasClosingPipe := strings.HasSuffix(raw, "|")
	if hasClosingPipe {
		before := raw[:len(raw)-1]
		hasClosingPipe = (len(before)-len(strings.TrimRight(before, `\`)))%2 == 0
	}
	if missing := pos.col - len(row.fields); missing >= 0 {
		// GFM synthesizes missing cells in a short row.
		field.prefix = " "
		if !hasClosingPipe {
			field.prefix = " | "
		}
		field.prefix += strings.Repeat(" | ", missing)
		field.suffix = " |"
	} else {
		if pos.col == 0 && !strings.HasPrefix(raw, "|") {
			field.prefix = "| "
		}
		if pos.col == len(row.fields)-1 && !hasClosingPipe {
			field.suffix = " |"
		}
	}
	p.cell = field
	p.state.Select(a, a)
	p.ready = false
}

// The widget has already applied the commit. Find its replacement using
// the unchanged suffix after the caret, then use the bound value to keep
// the added spaces in the widget's existing undo step.
func (field *cellInput) spaceCommit(caretRunes int) {
	before, after := field.saved, field.text
	runes := []rune(after)
	end := len(string(runes[:min(caretRunes, len(runes))]))
	suffix := after[end:]
	if !strings.HasSuffix(before, suffix) {
		return
	}
	oldEnd := len(before) - len(suffix)
	start := 0
	for start < min(oldEnd, end) && before[start] == after[start] {
		start++
	}
	for start < end && !utf8.RuneStart(after[start]) {
		start--
	}
	if start == end {
		return
	}
	// A cell starts in inline Markdown, including when its first token is
	// an HTML tag or the text looks like a block marker.
	const prefix = "cell "
	source := prefix + after
	offsets := spacingOffsets(source, len(prefix)+start, len(prefix)+end, true)
	if len(offsets) != 0 {
		caret := len(prefix) + end
		field.text = insertSpacing(source, len(prefix), len(source), offsets, &caret)
		field.spacingCaret = utf8.RuneCountInString(field.text[:caret-len(prefix)])
	}
}

func (p *page) writeCell(field *cellInput, value string) {
	b := p.state.Buffer
	if p.cell != field || field.version != b.Version() {
		return
	}
	field.text = value
	if field.saved == value {
		return
	}
	field.saved = value
	raw := cellNewlines.Replace(cellPipes(value, true))
	if b.Slice(field.start, field.end) == raw {
		return
	}
	if field.suffix == "" && field.end < b.Len() && b.Slice(field.end, field.end+1) == "|" && strings.HasSuffix(raw, "\\") {
		field.suffix = " "
	}
	b.Edit(editor.Edit{Start: field.start, End: field.end, Text: field.prefix + raw + field.suffix})
	field.start += len(field.prefix)
	field.end = field.start + len(raw)
	field.prefix, field.suffix = "", ""
	field.version = b.Version()
}

func (p *page) addGridRow(pos cellPosition, g editableTable) {
	row := g.rows[max(1, physicalRow(pos.row))]
	b := p.state.Buffer.Snapshot()
	prefix := b.Slice(b.LineStart(b.LineOf(row.start)), row.start)
	p.state.Buffer.Edit(editor.Edit{Start: row.end, End: row.end, Text: "\n" + prefix + "|" + strings.Repeat("  |", g.cols)})
	pos.row++
	p.editCell(pos)
}

func (p *page) changeGridColumn(pos cellPosition, g editableTable, insert bool) {
	var edits []editor.Edit
	for i, row := range g.rows {
		fields := row.fields
		for len(fields) < g.cols {
			fields = append(fields, "")
		}
		value := ""
		if i == 1 {
			value = "---"
		}
		if insert {
			fields = slices.Insert(fields, pos.col+1, value)
		} else {
			fields = slices.Delete(fields, pos.col, pos.col+1)
		}
		edits = append(edits, editor.Edit{Start: row.start, End: row.end, Text: "| " + strings.Join(fields, " | ") + " |"})
	}
	p.state.Buffer.Edit(edits...)
	if insert {
		pos.col++
	} else {
		pos.col = min(pos.col, g.cols-2)
	}
	p.editCell(pos)
}

func (p *page) tableMenu(m *ui.Menu, pos cellPosition, cols int) {
	row := m.Item("Insert row below").Chosen()
	col := m.Item("Insert column right").Chosen()
	m.Separator()
	dropRow := m.Item("Delete row").Disabled(pos.row == 0).Chosen()
	dropCol := m.Item("Delete column").Disabled(cols <= 1).Chosen()
	if !row && !col && !dropRow && !dropCol {
		return
	}
	p.inputMethod.UnmarkText()
	g, _, _, ok := p.gridAt(pos)
	if !ok {
		return
	}
	switch {
	case row:
		p.addGridRow(pos, g)
	case dropRow && pos.row > 0:
		r := g.rows[physicalRow(pos.row)]
		b := p.state.Buffer
		first := b.Snapshot().LineStart(b.Pos(r.start).Line)
		b.Edit(editor.Edit{Start: first - 1, End: r.end})
		pos.row = min(pos.row, len(g.rows)-3)
		p.editCell(pos)
	case col || dropCol && g.cols > 1:
		p.changeGridColumn(pos, g, col)
	}
}

func (p *page) applyCellStyles(field *cellInput, in ui.Element) {
	for _, style := range field.styles {
		raw := field.text
		runes := []rune(raw)
		start, end := in.TextSelection()
		a, z := len(string(runes[:start])), len(string(runes[:end]))
		edit, a, z, active := style.toggle(func(start, end int) string { return raw[start:end] }, len(raw), a, z)
		if edit != (editor.Edit{}) {
			in.ReplaceText(utf8.RuneCountInString(raw[:edit.Start]), utf8.RuneCountInString(raw[:edit.End]), edit.Text)
		}
		in.SetTextSelection(utf8.RuneCountInString(field.text[:a]), utf8.RuneCountInString(field.text[:z]))
		p.showStyleCue(style.label, style.glyph, active)
	}
	if len(field.styles) > 0 {
		p.writeCell(field, field.text)
		field.styles = field.styles[:0]
	}
}

func (p *page) cellKey(field *cellInput, k ui.TextKey) bool {
	if style := styleShortcut(k.Key, k.Mods); style.label != "" {
		// TextKey exposes the current text. The rebuilt element exposes the
		// selection and can replace it as a step of the cell's undo history.
		field.styles = append(field.styles, style)
		return true
	}
	if k.Mods != 0 && k.Mods != ui.Shift {
		return false
	}
	if k.Key == ui.KeyEnter && k.Mods == ui.Shift {
		return false // Let the text area insert its normal multiline Enter.
	}
	if k.Key != ui.KeyTab && k.Key != ui.KeyEnter && k.Key != ui.KeyEscape {
		return false
	}
	p.writeCell(field, k.Text())
	pos := field.cellPosition
	g, _, _, ok := p.gridAt(pos)
	if !ok {
		return false
	}
	if k.Key == ui.KeyEscape {
		b := p.state.Buffer
		end := g.rows[len(g.rows)-1].end
		if end < b.Len() {
			end++
		}
		p.state.Select(end, end)
		p.cell = nil
		p.refocusBody = true
		p.ready = false
		return true
	}
	step := 1
	if k.Mods == ui.Shift {
		step = -1
	}
	if k.Key == ui.KeyEnter {
		pos.row++
	} else {
		pos.col += step
		if pos.col == g.cols {
			pos.col = 0
			pos.row++
		} else if pos.col < 0 {
			pos.col = g.cols - 1
			pos.row--
		}
	}
	if pos.row < 0 {
		return true
	}
	if pos.row >= len(g.rows)-1 {
		pos.row--
		p.addGridRow(pos, g)
	} else {
		p.editCell(pos)
	}
	return true
}

func (a *App) insertTable() {
	a.insertTableSize(2, 2, -1, -1)
}
