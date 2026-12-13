package collab

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/markdown/parser"
)

// PlainReply converts only agent comments. Mark the result so a literal such
// as **example** inside code is never interpreted again on another device.
func (ev Event) PlainReply() Event {
	if ev.Kind == KindComment && ev.Author == AuthorAgent && !ev.PlainText {
		ev.Body = plainReplyText(ev.Body)
		ev.PlainText = true
	}
	return ev
}

// FormatReplies is for detached view data only. Sync and persistence use
// the original events, including the exact bytes of historical comments.
func FormatReplies(events []Event) {
	for i := range events {
		events[i] = events[i].PlainReply()
	}
}

// Work on source ranges so whitespace, line breaks, punctuation and bare
// addresses survive. The parser keeps formatting inside code spans opaque.
func plainReplyText(src string) string {
	if !strings.ContainsAny(src, "*_`~[#<+-") {
		return src
	}
	doc := parser.New(parser.GFM)
	doc.Set(src)
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	for i := 1; i < doc.Len(); i++ {
		block := doc.Block(i)
		in := doc.Inlines(i)
		switch block.Kind {
		case parser.CodeBlock:
			if block.Fenced {
				edits = append(edits, edit{block.Start, block.End, strings.TrimSuffix(doc.Lines(i), "\n")})
			}
		case parser.Heading:
			if len(in) > 0 {
				edits = append(edits, edit{block.Start, in[0].Start, ""}, edit{inlineEnd(in), block.End, ""})
			}
		case parser.Item:
			if !doc.Block(block.Parent).Ordered {
				edits = append(edits, edit{block.Start, block.Start + 1, "•"})
			}
		}
		for j, n := range in {
			switch n.Kind {
			case parser.Code:
				// CommonMark folds line endings inside a code span to spaces.
				// Keep the literal source when it spans multiple lines.
				literal := n.Text
				if raw := src[n.Start:n.End]; strings.Contains(raw, "\n") {
					literal = strings.Trim(raw, "`")
				}
				edits = append(edits, edit{n.Start, n.End, literal})
			case parser.Strong, parser.Emphasis, parser.Strikethrough:
				// Numeric products such as 2*3*4 also parse as emphasis.
				if n.Start > 0 && n.End < len(src) && src[n.Start] == '*' && isDigit(src[n.Start-1]) && isDigit(src[n.End]) {
					continue
				}
				width := 1
				if n.Kind == parser.Strong || n.Kind == parser.Strikethrough && strings.HasPrefix(src[n.Start:n.End], "~~") {
					width = 2
				}
				edits = append(edits, edit{n.Start, n.Start + width, ""}, edit{n.End - width, n.End, ""})
			case parser.Link, parser.Image:
				if n.Auto {
					if src[n.Start] == '<' && src[n.End-1] == '>' {
						edits = append(edits, edit{n.Start, n.End, src[n.Start+1 : n.End-1]})
					}
					continue
				}
				if n.Next == j+1 {
					edits = append(edits, edit{n.Start, n.End, n.Dest})
					continue
				}
				first := in[j+1].Start
				last := inlineEnd(in[j+1 : n.Next])
				suffix := ""
				if n.Dest != "" && src[first:last] != n.Dest {
					suffix = " (" + n.Dest + ")"
				}
				edits = append(edits, edit{n.Start, first, ""}, edit{last, n.End, suffix})
			}
		}
	}
	if len(edits) == 0 {
		return src
	}
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(a.start, b.start) })
	var out strings.Builder
	pos := 0
	for _, e := range edits {
		if e.start < pos || e.end < e.start || e.end > len(src) {
			continue
		}
		out.WriteString(src[pos:e.start])
		out.WriteString(e.text)
		pos = e.end
	}
	out.WriteString(src[pos:])
	return out.String()
}

// A flat inline list ends with the deepest child, which can end before
// its enclosing emphasis or link. Include the closing delimiters too.
func inlineEnd(in []parser.Inline) int {
	end := 0
	for _, n := range in {
		end = max(end, n.End)
	}
	return end
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
