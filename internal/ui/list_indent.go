package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// indentList moves whole items, including their continuation lines and children.
// Buffer.Edit maps the selection across all prefix changes in one undo step.
func (p *page) indentList(outdent bool) bool {
	if p.inputMethod.marked != nil || len(p.state.Selections()) != 1 {
		return false
	}
	b := p.state.Buffer
	original := b.Snapshot()
	s := p.state.Selection()
	first, last := original.LineOf(s.Start()), original.LineOf(s.End())
	if last > first && s.End() == original.LineStart(last) {
		last--
	}
	if raw := original.Line(first); raw != "" && strings.Trim(raw, " >\t") == "" {
		if item, ok := p.listAt(original, first); ok {
			first = item.line
		}
	}

	doc, text := p.markdown, original
	source := p.inputMethod.text()
	doc.Set(source)
	// An empty nested bullet can temporarily parse as a setext underline.
	// Give it content for structural lookup only. Line numbers still match.
	raw := text.Line(first)
	if m := itemPrefix.FindStringSubmatch(raw); (m[3] != "" || m[4] != "") && m[7] == "" && len(m[0]) == len(raw) {
		at := text.LineEnd(first)
		source = source[:at] + "x" + source[at:]
		doc = parser.New(parser.GFM | parser.ExtFootnotes)
		doc.Set(source)
		text = editor.NewBuffer(source).Snapshot()
	}
	i := editableListItem(doc, text, first)
	if i == 0 {
		return false
	}
	list := doc.Block(doc.Block(i).Parent)
	quotes := 0
	for k := list.Parent; k > 0; k = doc.Block(k).Parent {
		if doc.Block(k).Kind == parser.Quote {
			quotes++
		}
	}

	reference := list.Parent
	if !outdent {
		reference = precedingItem(doc, i)
	}
	ref := doc.Block(reference)
	target, ok := markerColumn(ref, text, quotes)
	// Top-level items have no parent to outdent to. A first item has no
	// preceding sibling to nest under. Consume Tab without inserting a tab.
	if !ok {
		return true
	}
	number := 0
	if !outdent {
		target += markerWidth(ref, text)
		if doc.Block(i).Ordered {
			number = nextChildNumber(doc, reference, doc.Block(i).Marker)
		}
	} else if ref.Ordered {
		number = ref.Number + 1
	}

	var edits []editor.Edit
	for k := i; k < list.Next; k = doc.Block(k).Next {
		item := doc.Block(k)
		column, ok := markerColumn(item, text, quotes)
		if !ok {
			return true
		}
		start := text.LineOf(item.Start)
		end := p.includePendingContinuation(original, text.LineOf(item.End))
		var digits string
		var digitWidth int
		if item.Ordered && number > 0 {
			digitWidth = strings.IndexByte(text.Line(start)[item.Start-text.LineStart(start):], item.Marker)
			digits = strconv.Itoa(min(number, 999999999)) // Markdown allows up to nine digits.
			number++
		}
		for line := start; line <= end; line++ {
			change := target - column
			newDigits, oldDigits := digits, digitWidth
			if line > start {
				change += len(digits) - digitWidth
				newDigits, oldDigits = "", 0
			}
			if edit, changed := shiftListPrefix(original, line, quotes, change, newDigits, oldDigits); changed {
				edits = append(edits, edit)
			}
		}
		if end >= last {
			b.Edit(edits...)
			return true
		}
	}
	return false // selection extends outside the list
}

func editableListItem(doc *parser.Document, text editor.Snapshot, line int) int {
	item := 0
	for i := 1; i < doc.Len(); i++ {
		block := doc.Block(i)
		if text.LineOf(block.Start) > line {
			break
		}
		if text.LineOf(block.End) < line {
			i = block.Next - 1
			continue
		}
		switch block.Kind {
		case parser.CodeBlock:
			return 0
		case parser.Item:
			item = i
		}
	}
	return item
}

// Items with different marker styles may sit next to each other in separate
// list nodes. A paragraph or other intervening block ends the relationship.
func precedingItem(doc *parser.Document, item int) int {
	listID := doc.Block(item).Parent
	if item > listID+1 {
		for i := listID + 1; i < item; i = doc.Block(i).Next {
			if doc.Block(i).Next == item {
				return i
			}
		}
	}
	list := doc.Block(listID)
	for i := list.Parent + 1; i < listID; i = doc.Block(i).Next {
		block := doc.Block(i)
		if block.Next == listID && block.Kind == parser.List {
			return lastChild(doc, i)
		}
	}
	return 0
}

func lastChild(doc *parser.Document, parent int) int {
	last := 0
	for i := parent + 1; i < doc.Block(parent).Next; i = doc.Block(i).Next {
		last = i
	}
	return last
}

func nextChildNumber(doc *parser.Document, parent int, marker byte) int {
	child := lastChild(doc, parent)
	if b := doc.Block(child); b.Kind == parser.List && b.Marker == marker {
		return doc.Block(lastChild(doc, child)).Number + 1
	}
	return 1
}

func (p *page) includePendingContinuation(text editor.Snapshot, end int) int {
	next := end + 1
	if next >= text.LineCount() {
		return end
	}
	raw := text.Line(next)
	if raw == "" || strings.Trim(raw, " >\t") != "" {
		return end
	}
	if _, ok := p.listAt(text, next); !ok {
		return end
	}
	for next < text.LineCount() && text.Line(next) == raw {
		end = next
		next++
	}
	return end
}

func markerColumn(item *parser.Block, text editor.Snapshot, quotes int) (int, bool) {
	if item.Kind != parser.Item {
		return 0, false
	}
	line := text.LineOf(item.Start)
	raw := text.Line(line)
	_, base := quoteMarker(raw, quotes)
	mark := item.Start - text.LineStart(line)
	if mark < base || strings.Trim(raw[base:mark], " \t") != "" {
		return 0, false // compact items such as "- - text" share a physical line
	}
	return markdownColumns(raw[:mark]) - markdownColumns(raw[:base]), true
}

func markerWidth(item *parser.Block, text editor.Snapshot) int {
	line := text.LineOf(item.Start)
	raw := text.Line(line)
	mark := item.Start - text.LineStart(line)
	marker := raw[mark:]
	width := strings.IndexAny(marker, " \t")
	if width < 0 {
		return len(marker) + 1
	}
	padding := len(marker) - len(strings.TrimLeft(marker[width:], " \t"))
	spaces := markdownColumns(raw[:mark+padding]) - markdownColumns(raw[:mark+width])
	if spaces > 4 || padding == len(marker) {
		spaces = 1
	}
	return width + spaces
}

func shiftListPrefix(text editor.Snapshot, line, quotes, change int, digits string, oldDigits int) (editor.Edit, bool) {
	raw := text.Line(line)
	_, base := quoteMarker(raw, quotes)
	indentEnd := len(raw) - len(strings.TrimLeft(raw[base:], " \t"))
	if indentEnd == len(raw) && indentEnd == base {
		return editor.Edit{}, false
	}
	width := markdownColumns(raw[:indentEnd]) - markdownColumns(raw[:base])
	replacement := strings.Repeat(" ", max(0, width+change)) + digits
	end := indentEnd + oldDigits
	at := text.LineStart(line)
	return editor.Edit{Start: at + base, End: at + end, Text: replacement}, raw[base:end] != replacement
}

func markdownColumns(prefix string) int {
	col := 0
	for _, r := range prefix {
		if r == '\t' {
			col += 4 - col%4
		} else {
			col++
		}
	}
	return col
}
