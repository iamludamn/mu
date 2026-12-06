package ui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

var itemPrefix = regexp.MustCompile(`^((?:[ \t]*>[ \t]?)*)([ \t]*)(?:(?:([-+*])|([0-9]{1,9})([.)]))([ \t]+)(\[[ xX]\](?:[ \t]+|$))?)?`)

func (p *page) writingBlock(text editor.Snapshot, line int) *parser.Block {
	p.markdown.Set(p.inputMethod.text())
	var inner *parser.Block
	for i := 1; i < p.markdown.Len(); i++ {
		block := p.markdown.Block(i)
		if text.LineOf(block.Start) > line {
			break
		}
		if text.LineOf(block.End) < line {
			i = block.Next - 1
			continue
		}
		switch block.Kind {
		case parser.Item, parser.Quote, parser.CodeBlock, parser.Table:
			inner = block
		}
	}
	return inner
}

func (p *page) inCode(line int) bool {
	block := p.writingBlock(p.state.Buffer.Snapshot(), line)
	return block != nil && block.Kind == parser.CodeBlock
}

func (p *page) continueQuote() bool {
	s, b := p.state.Selection(), p.state.Buffer
	text := b.Snapshot()
	line := text.LineOf(s.Start())
	if text.LineOf(s.End()) != line || p.inputMethod.marked != nil {
		return false
	}
	p.markdown.Set(b.String())
	depth := 0
	var quote *parser.Block
	for i := 1; i < p.markdown.Len(); i++ {
		block := p.markdown.Block(i)
		if text.LineOf(block.Start) > line {
			break
		}
		if block.Kind == parser.Quote {
			level := quoteDepth(p.markdown, block)
			if level >= depth && quoteLastLine(text, text.LineOf(block.End), level) >= line {
				quote, depth = block, level
			}
		}
	}
	if quote == nil {
		return false
	}
	raw := text.Line(line)
	marker, end := quoteMarker(raw, depth)
	first := text.LineOf(quote.Start)
	if line == first {
		marker = quote.Start - text.LineStart(line)
		end = quoteMarkerEnd(raw, marker)
	}
	if s.Start() < text.LineStart(line)+end {
		return false
	}
	if marker < 0 {
		raw = text.Line(first)
		marker = quote.Start - text.LineStart(first)
	}
	// A quote started in a list item needs the item's indentation on later lines.
	prefix := strings.Map(func(r rune) rune {
		switch r {
		case '>', ' ', '\t':
			return r
		default:
			return ' '
		}
	}, raw[:marker])
	p.state.Insert("\n" + prefix + "> ")
	return true
}

func quoteDepth(doc *parser.Document, block *parser.Block) int {
	depth := 1
	for parent := block.Parent; parent > 0; parent = doc.Block(parent).Parent {
		if doc.Block(parent).Kind == parser.Quote {
			depth++
		}
	}
	return depth
}

// The parser's source range can end before trailing marker-only lines.
func quoteLastLine(text editor.Snapshot, last, depth int) int {
	for last+1 < text.LineCount() {
		raw := text.Line(last + 1)
		start, end := quoteMarker(raw, depth)
		if start < 0 || strings.TrimSpace(raw[end:]) != "" {
			break
		}
		last++
	}
	return last
}

// On a lazy continuation, end still identifies the prefix that was present.
func quoteMarker(raw string, depth int) (start, end int) {
	for range depth {
		start = len(raw) - len(strings.TrimLeft(raw[end:], " \t"))
		if start == len(raw) || raw[start] != '>' {
			return -1, end
		}
		end = quoteMarkerEnd(raw, start)
	}
	return start, end
}

func quoteMarkerEnd(raw string, start int) int {
	end := start + 1
	if end < len(raw) && (raw[end] == ' ' || raw[end] == '\t') {
		end++
	}
	return end
}

// An item's continuation carries its Markdown content indentation, excluding
// the task checkbox. Its sibling carries a fresh marker and an unchecked box.
type listLine struct {
	line         int
	contentStart int
	continuation string
	sibling      string
}

func nextListMarker(m []string) string {
	mark := m[3]
	if m[4] != "" {
		n, _ := strconv.Atoi(m[4])
		mark = strconv.Itoa(min(n+1, 999999999)) + m[5]
	}
	mark += m[6]
	if m[7] != "" {
		mark += "[ ] "
	}
	return mark
}

func (p *page) listAt(text editor.Snapshot, line int) (listLine, bool) {
	// A freshly inserted continuation can consist entirely of its indent.
	// The parser ends the item at the last line containing text in that case.
	probe := line
	for probe > 0 && text.Line(probe) != "" && strings.Trim(text.Line(probe), " >\t") == "" {
		probe--
	}
	item := p.writingBlock(text, probe)
	// A quote nested in a list has its own Shift+Enter behavior.
	if item == nil || item.Kind != parser.Item {
		return listLine{}, false
	}
	first := text.LineOf(item.Start)
	raw := text.Line(first)
	col := item.Start - text.LineStart(first)
	m := itemPrefix.FindStringSubmatch(raw[col:])
	if m == nil || m[3] == "" && m[4] == "" {
		return listLine{}, false
	}
	// A list can start inside another item on the same line ("- - child").
	outer := strings.Map(func(r rune) rune {
		if r == '>' || r == '\t' {
			return r
		}
		return ' '
	}, raw[:col])
	markWidth := len(m[3]) + len(m[4]) + len(m[5])
	continuation := outer + strings.Repeat(" ", markWidth) + m[6]
	if probe != line {
		for n := probe + 1; n <= line; n++ {
			if text.Line(n) != continuation {
				return listLine{}, false
			}
		}
	}
	return listLine{first, col + len(m[0]), continuation, outer + nextListMarker(m)}, true
}

func (p *page) continueList() bool {
	s := p.state.Selection()
	text := p.state.Buffer.Snapshot()
	line := text.LineOf(s.Start())
	if p.inputMethod.marked != nil || len(p.state.Selections()) != 1 || text.LineOf(s.End()) != line {
		return false
	}
	item, ok := p.listAt(text, line)
	if !ok {
		return false
	}
	content := item.contentStart
	if line != item.line {
		raw := text.Line(line)
		content = len(raw) - len(strings.TrimLeft(raw, " >\t"))
	}
	if s.Start()-text.LineStart(line) < content {
		return false
	}
	p.state.Insert("\n" + item.continuation)
	return true
}

func (p *page) writeKey(key string) bool {
	s, b := p.state.Selection(), p.state.Buffer
	if !s.Empty() || p.inputMethod.marked != nil || len(p.state.Selections()) != 1 {
		return false
	}
	pos := b.Pos(s.Head)
	at := b.Offset(editor.Pos{Line: pos.Line})
	raw := b.Line(pos.Line)
	if key == " " {
		if s.Head == at+len(raw) && strings.TrimLeft(raw, " \t") == "[]" && !p.inCode(pos.Line) {
			p.state.Select(s.Head-2, s.Head)
			p.state.Insert("- [ ] ")
			return true
		}
		return false
	}
	if key != "\n" {
		return false
	}
	m := itemPrefix.FindStringSubmatch(raw)
	if m == nil || s.Head < at+len(m[0]) {
		return false
	}
	if m[3] == "" && m[4] == "" {
		if item, ok := p.listAt(b.Snapshot(), pos.Line); ok && item.line < pos.Line {
			if raw == item.continuation {
				p.state.Select(at, at+len(raw))
				p.state.Insert(item.sibling)
			} else {
				p.state.Insert("\n" + item.sibling)
			}
			return true
		}
		if m[1] == "" {
			return false
		}
	}
	block := p.writingBlock(b.Snapshot(), pos.Line)
	if block != nil && block.Kind == parser.CodeBlock {
		return false
	}
	next := "\n" + m[1] + m[2] + nextListMarker(m)
	if strings.TrimSpace(raw[len(m[0]):]) == "" {
		if (m[3] != "" || m[4] != "") && m[7] == "" {
			if block == nil || block.Kind != parser.Item || b.Pos(block.Start).Line != pos.Line {
				// A bare dash after prose can parse as a setext underline.
				// Separate the new list from its paragraph before continuing it.
				p.state.Select(at, s.Head)
				p.state.Insert(m[1] + "\n" + raw[:s.Head-at] + next)
				return true
			}
			if block == p.markdown.Block(block.Parent+1) {
				// Keep the first item; Return on a later empty item exits.
				p.state.Insert(next)
				return true
			}
		}
		kept := m[1]
		if m[3] == "" && m[4] == "" {
			kept = strings.TrimRight(kept, " \t")
			kept = kept[:strings.LastIndexByte(kept, '>')]
		}
		// A blank line prevents the next paragraph from becoming a lazy
		// continuation of the preceding list item or quotation.
		if pos.Line > 0 && strings.Trim(b.Line(pos.Line-1), " >\t") != "" {
			kept = strings.TrimRight(kept, " \t") + "\n" + kept
		}
		b.Edit(editor.Edit{Start: at, End: at + len(raw), Text: kept})
		p.state.Select(at+len(kept), at+len(kept))
		return true
	}
	p.state.Insert(next)
	return true
}

const styleCueDuration = 1100 * time.Millisecond

type styleCue struct {
	label  string
	glyph  string
	active bool
	until  time.Time
}

func (p *page) showStyleCue(label, glyph string, active bool) {
	p.cue = styleCue{label: label, glyph: glyph, active: active, until: time.Now().Add(styleCueDuration)}
}

func (p *page) styleCueOverlay(c *ui.Context) {
	remaining := time.Until(p.cue.until)
	if remaining <= 0 || p.cue.label == "" {
		return
	}
	c.After(remaining)
	t := c.Theme()
	text := p.cue.label
	dotColor := t.Accent
	labelColor := t.Text
	if !p.cue.active {
		text += " off"
		dotColor = t.TextMuted.Alpha(0.45)
		labelColor = t.TextMuted
	}
	ui.Row(c.Key("style-cue")).Absolute().Left(0).Right(0).Bottom(16).Justify(ui.Center).
		ZIndex(15).IgnoreInput(true).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(4, 11).Radius(99).
			Background(t.Surface).Border(1, t.Border).Label("Style status: " + text).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(dotColor)
			g := ui.Text(c, p.cue.glyph).FontSize(11).TextColor(labelColor)
			switch p.cue.glyph {
			case "B":
				g.FontWeight(700)
			case "I":
				g.Italic()
			case "U":
				g.Underline()
			case "<>":
				g.Font(theme.Mono)
			case "S":
				g.Strikethrough()
			}
			ui.Text(c, text).FontSize(11.5).TextColor(labelColor)
		})
	})
}

type inlineStyle struct {
	open, close, label, glyph string
}

func styleShortcut(key ui.Key, mods ui.Modifiers) inlineStyle {
	switch {
	case mods == commandKey() && key == ui.KeyB:
		return inlineStyle{"**", "**", "Bold", "B"}
	case mods == commandKey() && key == ui.KeyI:
		return inlineStyle{"*", "*", "Italic", "I"}
	case mods == commandKey() && key == ui.KeyU:
		return inlineStyle{"<u>", "</u>", "Underline", "U"}
	case mods == commandKey() && key == ui.KeyE:
		return inlineStyle{"`", "`", "Code", "<>"}
	case mods == commandKey()|ui.Shift && key == ui.KeyS:
		return inlineStyle{"~~", "~~", "Strikethrough", "S"}
	default:
		return inlineStyle{}
	}
}

// toggle returns a byte-based edit and the resulting selection. Stepping past
// a closer only moves the caret, so it returns an empty edit.
func (style inlineStyle) toggle(slice func(int, int) string, size, a, z int) (edit editor.Edit, start, end int, active bool) {
	raw := slice(a, z)
	open, close := style.open, style.close
	if open == "`" && strings.Contains(raw, "`") {
		for strings.Contains(raw, open) {
			open += "`"
		}
		close = open
		if strings.HasPrefix(raw, "`") || strings.HasSuffix(raw, "`") {
			open += " "
			close = " " + close
		}
	}
	if a >= len(open) && z+len(close) <= size && slice(a-len(open), a) == open && slice(z, z+len(close)) == close {
		return editor.Edit{Start: a - len(open), End: z + len(close), Text: raw}, a - len(open), z - len(open), false
	}
	if a == z && z+len(close) <= size && slice(z, z+len(close)) == close {
		return editor.Edit{}, z + len(close), z + len(close), false
	}
	return editor.Edit{Start: a, End: z, Text: open + raw + close}, a + len(open), z + len(open), true
}

func (p *page) styleKey(key ui.Key, mods ui.Modifiers) bool {
	style := styleShortcut(key, mods)
	if style.label == "" {
		return false
	}
	p.inputMethod.UnmarkText()
	st := &p.state
	snapshot := st.Buffer.Snapshot()
	selections := st.Selections()
	primary := slices.Index(selections, st.Selection())
	edits := make([]editor.Edit, 0, len(selections))
	delta := 0
	var active bool
	for i, selection := range selections {
		edit, a, z, wrapped := style.toggle(snapshot.Slice, snapshot.Len(), selection.Start(), selection.End())
		if i == primary {
			active = wrapped
		}
		if edit != (editor.Edit{}) {
			if n := len(edits); n > 0 && edit.Start < edits[n-1].End {
				// Adjacent selections can share a closing/opening delimiter.
				shared := edits[n-1].End - edit.Start
				edit.Start += shared
				a += shared
				z += shared
			}
			edits = append(edits, edit)
		}
		if selection.Head < selection.Anchor {
			a, z = z, a
		}
		selections[i] = editor.Selection{Anchor: a + delta, Head: z + delta}
		if edit != (editor.Edit{}) {
			delta += len(edit.Text) - (edit.End - edit.Start)
		}
	}
	st.Buffer.Transact(func() { st.Buffer.Edit(edits...) })
	setSpacingSelections(st, selections, primary)
	p.showStyleCue(style.label, style.glyph, active)
	return true
}
