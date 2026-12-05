package ui

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

var spacingURL = regexp.MustCompile("(?i)(?:https?://|mailto:)[^\\s\\p{Z}<>|`，。！？；：（）「」《》、]*")

var unfinishedSpacingTag = regexp.MustCompile(`</?[A-Za-z][A-Za-z0-9-]*(?:[ \t]+(?:[^<>"']|"[^"]*"|'[^']*')*(?:"[^"]*|'[^']*)?)?$`)

func asciiAlphanumeric(r rune) bool {
	return 'A' <= r && r <= 'Z' || 'a' <= r && r <= 'z' || '0' <= r && r <= '9'
}

func spacingBoundary(left, right rune) bool {
	return unicode.Is(unicode.Han, left) && asciiAlphanumeric(right) ||
		asciiAlphanumeric(left) && unicode.Is(unicode.Han, right)
}

func hasSpacingBoundary(left rune, inserted string, right rune) bool {
	for _, next := range inserted {
		if spacingBoundary(left, next) {
			return true
		}
		left = next
	}
	return spacingBoundary(left, right)
}

// spacingOffsets finds boundaries in the source after a commit. Only the
// committed range and its two edges are candidates during live editing.
func spacingOffsets(source string, start, end int, live bool) []int {
	var offsets []int
	prev, _ := utf8.DecodeLastRuneInString(source[:start])
	for i := start; i <= end && i < len(source); {
		next, size := utf8.DecodeRuneInString(source[i:])
		if spacingBoundary(prev, next) {
			offsets = append(offsets, i)
		}
		prev = next
		i += size
	}
	if len(offsets) == 0 {
		return nil
	}
	offsets = proseSpacingOffsets(source, offsets, false)
	if live && len(offsets) != 0 {
		// Heal unfinished syntax on the edited line even if the note has
		// later blocks. The complete parse above also protects syntax that
		// closes on a later line.
		tail := len(source)
		if n := strings.IndexByte(source[end:], '\n'); n >= 0 {
			tail = end + n
		}
		offsets = proseSpacingOffsets(source[:tail], offsets, true)
		lineStart := strings.LastIndexByte(source[:end], '\n') + 1
		if tag := unfinishedSpacingTag.FindStringIndex(source[lineStart:tail]); tag != nil {
			offsets = slices.DeleteFunc(offsets, func(at int) bool { return at > lineStart+tag[0] })
		}
	}
	if len(offsets) == 0 {
		return nil
	}
	urls := spacingURL.FindAllStringIndex(source, -1)
	return slices.DeleteFunc(offsets, func(at int) bool {
		for len(urls) > 0 && urls[0][1] < at {
			urls = urls[1:]
		}
		return len(urls) > 0 && urls[0][0] < at && at <= urls[0][1]
	})
}

func proseSpacingOffsets(source string, offsets []int, streaming bool) []int {
	doc := parser.New(parser.GFM | parser.ExtFootnotes)
	doc.SetStreaming(streaming)
	doc.Set(source)
	var allowed []int
	for i := 1; i < doc.Len(); i++ {
		block := doc.Block(i)
		if block.Start > offsets[len(offsets)-1] {
			break
		}
		if block.End < offsets[0] || block.Kind == parser.CodeBlock || block.Kind == parser.HTMLBlock {
			i = block.Next - 1
			continue
		}
		inlines := doc.Inlines(i)
		underline := 0
		for j := 0; j < len(inlines); j++ {
			node := inlines[j]
			switch node.Kind {
			case parser.Link, parser.Image:
				// Only explicit links have labels that can safely change.
				// Reference labels can also be the lookup key.
				if node.Auto || node.Next == j+1 {
					j = node.Next - 1
					continue
				}
				labelEnd := node.Start
				for child := j + 1; child < node.Next; child = inlines[child].Next {
					labelEnd = inlines[child].End
				}
				if !node.Pending && !strings.HasPrefix(strings.TrimLeft(source[labelEnd:node.End], " \t\n"), "](") {
					j = node.Next - 1
				}
			case parser.HTML:
				switch strings.ToLower(node.Text) {
				case "<u>":
					underline++
				case "</u>":
					underline = max(0, underline-1)
				}
			case parser.Text:
				if underline == 0 {
					k, _ := slices.BinarySearch(offsets, node.Start)
					for ; k < len(offsets) && offsets[k] <= node.End; k++ {
						allowed = append(allowed, offsets[k])
					}
				}
			}
		}
	}
	return slices.Compact(allowed)
}

// insertSpacing returns the formatted source slice and adds the spaces to
// positions strictly after them, leaving an end caret before a trailing space.
func insertSpacing(source string, start, end int, offsets []int, positions ...*int) string {
	var out strings.Builder
	out.Grow(end - start + len(offsets))
	for _, pos := range positions {
		before, _ := slices.BinarySearch(offsets, *pos)
		*pos += before
	}
	for _, at := range offsets {
		out.WriteString(source[start:at])
		out.WriteByte(' ')
		start = at
	}
	out.WriteString(source[start:end])
	return out.String()
}

func (a *App) formatCJKSpacing() {
	p := a.page
	p.inputMethod.UnmarkText()
	p.cell = nil
	p.ready = false
	a.focusEditor = true
	source := p.inputMethod.text()
	offsets := spacingOffsets(source, 0, len(source), false)
	if len(offsets) == 0 {
		return
	}
	selections := p.state.Selections()
	primary := slices.Index(selections, p.state.Selection())
	for i := range selections {
		s := &selections[i]
		anchor, _ := slices.BinarySearch(offsets, s.Anchor)
		head, _ := slices.BinarySearch(offsets, s.Head)
		s.Anchor += anchor
		s.Head += head
	}
	edits := make([]editor.Edit, len(offsets))
	for i, at := range offsets {
		edits[i] = editor.Edit{Start: at, End: at, Text: " "}
	}
	p.state.Buffer.Edit(edits...)
	setSpacingSelections(&p.state, selections, primary)
}

// The state returns selections in source order and takes the last supplied
// selection as the primary caret.
func setSpacingSelections(state *editor.State, selections []editor.Selection, primary int) {
	main := selections[primary]
	copy(selections[primary:], selections[primary+1:])
	selections[len(selections)-1] = main
	state.SetSelections(selections...)
}
