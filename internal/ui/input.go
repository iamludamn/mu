package ui

import (
	"cmp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Native text services count UTF-16 units. Keep their provisional document
// separate so a save, including a background/close flush, only sees commits.
type textInput struct {
	state     *editor.State
	stored    *editor.Buffer
	marked    *ui.TextInputRange
	original  editor.Selection
	width     float32
	gutters   map[int]string
	quotePads map[int][]editor.Inlay
	writeKey  func(string) bool

	cached  *editor.Buffer
	version uint64
	source  string
	syntax  editor.Highlighter
}

func (in *textInput) text() string {
	b := in.state.Buffer
	if in.cached != b || in.version != b.Version() {
		in.cached, in.version, in.source = b, b.Version(), b.String()
		in.syntax = nil
	}
	return in.source
}

func (in *textInput) bytes(r ui.TextInputRange) (int, int) {
	s := in.text()
	return ui.UTF16ByteOffset(s, min(r.Start, r.End)), ui.UTF16ByteOffset(s, max(r.Start, r.End))
}

func (in *textInput) units(a, z int) ui.TextInputRange {
	s := in.text()
	start := ui.UTF16Len(s[:a])
	return ui.TextInputRange{Start: start, End: start + ui.UTF16Len(s[a:z])}
}

func (in *textInput) Selection() ui.TextInputSelection {
	s := in.state.Selection()
	return ui.TextInputSelection{Range: in.units(s.Start(), s.End()), Reversed: s.Head < s.Anchor}
}

func (in *textInput) SetTextSelection(r ui.TextInputRange) {
	a, z := in.bytes(r)
	if m := in.marked; m != nil && (min(r.Start, r.End) < m.Start || max(r.Start, r.End) > m.End) {
		in.UnmarkText()
	}
	in.state.Select(a, z)
}

func (in *textInput) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	a, z := in.bytes(r)
	return in.text()[a:z], in.units(a, z)
}

func (in *textInput) MarkedRange() (ui.TextInputRange, bool) {
	if in.marked != nil {
		return *in.marked, true
	}
	return ui.TextInputRange{}, false
}

func (in *textInput) target(r *ui.TextInputRange) (int, int) {
	if r != nil {
		return in.bytes(*r)
	}
	if in.marked != nil {
		return in.bytes(*in.marked)
	}
	s := in.state.Selection()
	return s.Start(), s.End()
}

func (in *textInput) SetMarkedText(r *ui.TextInputRange, s string, selected ui.TextInputRange) {
	a, z := in.target(r)
	if s == "" && r == nil {
		in.cancel()
		return
	}
	if in.marked == nil {
		in.original = in.state.Selection()
		y := in.state.ScrollY()
		in.state.Buffer = editor.NewBuffer(in.text())
		in.state.Buffer.SetLanguage(in.stored.Language())
		in.state.SetScrollY(y)
	}
	in.state.Buffer.Edit(editor.Edit{Start: a, End: z, Text: s})
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	m := in.units(a, a+len(s))
	in.marked = &m
	in.state.Select(a+ui.UTF16ByteOffset(s, selected.Start), a+ui.UTF16ByteOffset(s, selected.End))
	if s == "" {
		in.UnmarkText()
	}
}

func (in *textInput) cancel() {
	if in.marked == nil {
		return
	}
	y := in.state.ScrollY()
	in.state.Buffer, in.marked = in.stored, nil
	in.state.Select(in.original.Anchor, in.original.Head)
	in.state.SetScrollY(y)
}

func (in *textInput) ReplaceText(r *ui.TextInputRange, s string) {
	a, z := in.target(r)
	if r == nil && in.marked == nil && in.writeKey != nil && (s == " " || s == "\n") && in.writeKey(s) {
		return
	}
	if in.marked != nil {
		in.state.Buffer.Edit(editor.Edit{Start: a, End: z, Text: s})
		at := a + len(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
		in.state.Select(at, at)
		in.UnmarkText()
		return
	}
	if r != nil {
		in.state.Select(a, z)
	}
	if s != "" {
		in.state.Insert(s)
		return
	}
	if a != z {
		in.state.Buffer.Edit(editor.Edit{Start: a, End: z})
		in.state.Select(a, a)
	}
}

func (in *textInput) UnmarkText() {
	if in.marked == nil {
		return
	}
	sel := in.state.Selection()
	before, after := in.stored.String(), in.text()
	y := in.state.ScrollY()
	in.state.Buffer, in.marked = in.stored, nil
	// Apply only the replacement to the original buffer. Its undo history,
	// untouched line endings and the original Markdown stay intact.
	i := 0
	for i < len(before) && i < len(after) && before[i] == after[i] {
		i++
	}
	for i > 0 && i < len(before) && !utf8.RuneStart(before[i]) {
		i--
	}
	a, z := len(before), len(after)
	for a > i && z > i && before[a-1] == after[z-1] {
		a--
		z--
	}
	for a < len(before) && !utf8.RuneStart(before[a]) {
		a++
		z++
	}
	if i != a || i != z {
		in.stored.Edit(editor.Edit{Start: i, End: a, Text: after[i:z]})
	}
	in.state.Select(sel.Anchor, sel.Head)
	in.state.SetScrollY(y)
}

// Project a visible source line with the same replacements as the editor.
// Each UTF-16 hit-test position maps back to a byte in the source.
func (in *textInput) lineGeometry(line int) (*ui.TextLayout, []int) {
	return in.projectLine(line, in.state.LineStyles(), in.state.Replacements(), in.quotePads[line], in.width-12)
}

func (in *textInput) lineFont(line int, styles []editor.LineStyle) ui.Font {
	font := in.state.Font
	font.LineHeight = in.state.LineHeight
	i := sort.Search(len(styles), func(i int) bool { return styles[i].Line >= line })
	if i < len(styles) && styles[i].Line == line {
		style := styles[i]
		font.Family = cmp.Or(style.Font.Family, font.Family)
		font.Size = cmp.Or(style.Font.Size, font.Size)
		font.Weight = cmp.Or(style.Font.Weight, font.Weight)
		font.LineHeight = cmp.Or(style.LineHeight, font.LineHeight)
	}
	return font
}

func (in *textInput) projectLine(line int, styles []editor.LineStyle, replacements []editor.Replacement, pads []editor.Inlay, wrapWidth float32) (*ui.TextLayout, []int) {
	b := in.state.Buffer
	start := b.Offset(editor.Pos{Line: line})
	raw := b.Line(line)
	end := start + len(raw)
	in.text()
	if in.syntax == nil && b.Language() != nil && b.Language().Tokenizer != nil {
		in.syntax = editor.NewTokenHighlighter(b.Language().Tokenizer, b.Snapshot())
	}
	var tokens []editor.Token
	if in.syntax != nil {
		in.syntax.Highlight(line, 5*time.Millisecond)
		tokens, _ = in.syntax.Tokens(line, raw, nil)
	}
	font := in.lineFont(line, styles)
	mapping := []int{start}
	var spans []ui.Span
	if prefix := in.gutters[line]; prefix != "" {
		spans = append(spans, ui.Span{Text: prefix})
		for range len(prefix) {
			mapping = append(mapping, start)
		}
	}
	textRun := func(a, z int) {
		i := sort.Search(len(tokens), func(i int) bool { return start+tokens[i].End > a })
		for a < z {
			next := z
			span := ui.Span{}
			if i < len(tokens) {
				next = min(z, start+tokens[i].End)
				if theme := in.state.Theme; theme != nil {
					face := theme.Tokens[tokens[i].Kind]
					span.Italic = face.Italic
					if face.Bold {
						span.Weight = 700
						if font.Weight >= 700 {
							span.Weight = 900
						}
					}
				}
				i++
			}
			span.Text = raw[a-start : next-start]
			spans = append(spans, span)
			for _, r := range span.Text {
				if r > 0xffff {
					mapping = append(mapping, a)
				}
				a += utf8.RuneLen(r)
				mapping = append(mapping, a)
			}
		}
	}
	literal := func(a, z int) {
		for len(pads) > 0 && pads[0].Offset <= z {
			pad := pads[0]
			pads = pads[1:]
			if pad.Offset < a {
				continue
			}
			textRun(a, pad.Offset)
			spans = append(spans, ui.Span{Text: pad.Text})
			for range pad.Text {
				mapping = append(mapping, pad.Offset)
			}
			a = pad.Offset
		}
		textRun(a, z)
	}
	pos := start
	first := sort.Search(len(replacements), func(i int) bool { return replacements[i].End > start })
	for _, r := range replacements[first:] {
		if r.End <= start {
			continue
		}
		if r.Start > end {
			break
		}
		a, z := max(start, r.Start), min(end, r.End)
		if a < pos || z < a {
			continue
		}
		literal(pos, a)
		switch {
		case r.Content != nil:
			spans = append(spans, ui.Span{Text: "\ufffc", ObjectWidth: r.Width, ObjectHeight: font.Size})
			mapping = append(mapping, z)
		case r.Text != "":
			spans = append(spans, ui.Span{Text: r.Text})
			for range ui.UTF16Len(r.Text) {
				mapping = append(mapping, z)
			}
		default:
			mapping[len(mapping)-1] = z
		}
		pos = z
	}
	literal(pos, end)
	// With scrollbars hidden, the editor wraps inside its 8-point left and 4-point right padding.
	return ui.ShapeRichText(spans, font, max(1, wrapWidth)), mapping
}

// The editable boundary is after any display-only space at this offset.
func (in *textInput) layoutIndex(line int, mapping []int, offset int) int {
	i := sort.SearchInts(mapping, offset)
	for _, pad := range in.quotePads[line] {
		if pad.Offset == offset {
			return min(len(mapping)-1, i+ui.UTF16Len(pad.Text))
		}
	}
	return i
}

func (in *textInput) BoundsForRange(r ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	a, z := in.bytes(r)
	line := in.state.Buffer.Pos(a).Line
	y := float32(in.state.LineTop(line) - in.state.ScrollY())
	viewH := float32(in.state.ViewportHeight())
	if viewH <= 0 || y > viewH {
		return ui.Rect{}, r, false
	}
	lay, m := in.lineGeometry(line)
	cr := lay.Caret(in.layoutIndex(line, m, a))
	if z > a && z <= m[len(m)-1] {
		last := lay.Caret(in.layoutIndex(line, m, z))
		if last.Y == cr.Y {
			cr.W = max(1, last.X-cr.X)
		} else {
			z = a
		}
	} else {
		z = a
	}
	cr.X += 8
	cr.Y += y
	if cr.Y+cr.H < 0 || cr.Y > viewH {
		return ui.Rect{}, r, false
	}
	return cr, in.units(a, z), true
}

func (in *textInput) IndexForPoint(point ui.Point) (int, bool) {
	y := float64(point.Y) + in.state.ScrollY()
	n := in.state.Buffer.LineCount()
	line := max(0, sort.Search(n, func(i int) bool { return in.state.LineTop(i) > y })-1)
	lay, m := in.lineGeometry(line)
	pos := lay.IndexAt(ui.Point{X: point.X - 8, Y: float32(y - in.state.LineTop(line))})
	return in.units(m[min(pos, len(m)-1)], m[min(pos, len(m)-1)]).Start, true
}
