package ui

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

var itemPrefix = regexp.MustCompile(`^((?:[ \t]*>[ \t]?)*)([ \t]*)(?:(?:([-+*])|([0-9]{1,9})([.)]))([ \t]+)(\[[ xX]\](?:[ \t]+|$))?)?`)

func (p *page) inCode(line int) bool {
	b := p.state.Buffer
	p.markdown.Set(b.String())
	for i := 1; i < p.markdown.Len(); i++ {
		block := p.markdown.Block(i)
		if b.Pos(block.Start).Line > line {
			break
		}
		if block.Kind == parser.CodeBlock && b.Pos(block.End).Line >= line {
			return true
		}
	}
	return false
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

func (p *page) writeKey(key string) bool {
	s, b := p.state.Selection(), p.state.Buffer
	if !s.Empty() || p.inputMethod.marked != nil {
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
	if m == nil || (m[1] == "" && m[3] == "" && m[4] == "") || s.Head < at+len(m[0]) || p.inCode(pos.Line) {
		return false
	}
	if strings.TrimSpace(raw[len(m[0]):]) == "" {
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
	mark := m[3]
	if m[4] != "" {
		n, _ := strconv.Atoi(m[4])
		mark = strconv.Itoa(n+1) + m[5]
	}
	task := ""
	if m[7] != "" {
		task = "[ ] "
	}
	p.state.Insert("\n" + m[1] + m[2] + mark + m[6] + task)
	return true
}

func (p *page) styleKey(key ui.Key, mods ui.Modifiers) bool {
	open, close := "", ""
	switch {
	case mods == commandKey() && key == ui.KeyB:
		open, close = "**", "**"
	case mods == commandKey() && key == ui.KeyI:
		open, close = "*", "*"
	case mods == commandKey() && key == ui.KeyU:
		open, close = "<u>", "</u>"
	case mods == commandKey() && key == ui.KeyE:
		open, close = "`", "`"
	case mods == commandKey()|ui.Shift && key == ui.KeyS:
		open, close = "~~", "~~"
	default:
		return false
	}
	p.inputMethod.UnmarkText()
	st := &p.state
	b := st.Buffer
	s := st.Selection()
	a, z := s.Start(), s.End()
	if a >= len(open) && z+len(close) <= b.Len() && b.Slice(a-len(open), a) == open && b.Slice(z, z+len(close)) == close {
		text := b.Slice(a, z)
		b.Edit(editor.Edit{Start: a - len(open), End: z + len(close), Text: text})
		st.Select(a-len(open), z-len(open))
		return true
	}
	if a == z && z+len(close) <= b.Len() && b.Slice(z, z+len(close)) == close {
		st.Select(z+len(close), z+len(close))
		return true
	}
	raw := b.Slice(a, z)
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
	st.Insert(open + raw + close)
	st.Select(a+len(open), z+len(open))
	return true
}
