package ui

import (
	"cmp"
	"math"
	"slices"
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
	state           *editor.State
	stored          *editor.Buffer
	marked          *ui.TextInputRange
	original        []editor.Selection
	primary         int
	discardOnUnmark func(int) bool
	cancelIME       bool
	refreshSlash    func()
	viewport        *compositionViewport
	savedViewport   *compositionViewport
	wrapWidth       float32
	gutters         map[int]string
	quotePads       map[int][]editor.Inlay
	listLines       map[int]bool
	writeKey        func(string) bool
	inCode          func(int) bool
	onKeySound      func(keySoundKind)
	onSlash         func()
	layoutDocument  func() bool
	layoutResets    uint64

	cached  *editor.Buffer
	version uint64
	source  string
	syntax  editor.Highlighter
}

// Keep a source-line anchor for cancellation and switches that reset layout.
type compositionViewport struct {
	first, last int
	offset      float64
}

func (in *textInput) captureViewport() *compositionViewport {
	if in.state.ViewportHeight() <= 0 {
		return nil
	}
	scroll := in.state.ScrollY()
	first := in.lineAt(scroll)
	last := in.lineAt(scroll + in.state.ViewportHeight())
	return &compositionViewport{first, last, scroll - in.state.LineTop(first)}
}

func (in *textInput) switchBuffer(buffer *editor.Buffer) {
	if in.state.UseCompositionBuffer(buffer) {
		return
	}
	if in.viewport == nil {
		in.viewport = in.captureViewport()
	}
	in.layoutResets++
	in.state.Buffer = buffer
	// Bind the buffer before editing it so mygo follows the edit and installs
	// its syntax highlighter before measuring the new text.
	in.state.Selection()
}

func (in *textInput) restoreViewport() {
	v := in.viewport
	if v == nil {
		return
	}
	in.viewport = nil
	st := in.state
	text := st.Buffer.Snapshot()
	// Measure both sides of the viewport before restoring scroll. Rows above
	// it contribute to LineTop, and rows below it affect the scroll limit.
	first := min(v.first, text.LineCount()-1)
	lo, hi := 0, text.LineCount()-1
	if text.LineCount() > 1024 || text.Len() > 256<<10 {
		lo, hi = max(0, first-256), min(hi, v.last+256)
	}
	st.MeasureLines(lo, hi)
	st.SetScrollY(st.LineTop(first) + v.offset)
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
	s := in.state.Buffer.Snapshot()
	return s.ByteOffset(min(r.Start, r.End)), s.ByteOffset(max(r.Start, r.End))
}

func (in *textInput) units(a, z int) ui.TextInputRange {
	s := in.state.Buffer.Snapshot()
	return ui.TextInputRange{Start: s.UTF16Offset(a), End: s.UTF16Offset(z)}
}

func (in *textInput) Selection() ui.TextInputSelection {
	s := in.state.Selection()
	return ui.TextInputSelection{Range: in.units(s.Start(), s.End()), Reversed: s.Head < s.Anchor}
}

func (in *textInput) SetTextSelection(r ui.TextInputRange) {
	a, z := in.bytes(r)
	if m := in.marked; m != nil && (min(r.Start, r.End) < m.Start || max(r.Start, r.End) > m.End) {
		in.commitMarkedText(&a, &z)
	}
	in.state.Select(a, z)
}

func (in *textInput) TextForRange(r ui.TextInputRange) (string, ui.TextInputRange) {
	a, z := in.bytes(r)
	return in.state.Buffer.Snapshot().Slice(a, z), in.units(a, z)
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
	if s != "" && in.onKeySound != nil {
		in.onKeySound(keyNormal)
	}
	if in.marked == nil {
		in.original = in.state.Selections()
		in.primary = slices.Index(in.original, in.state.Selection())
		in.savedViewport = in.captureViewport()
		in.switchBuffer(in.stored.Fork())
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
	// The preedit may have scrolled several wrapped rows to reveal its caret.
	// Cancel returns to the viewport of the original selection.
	in.viewport = in.savedViewport
	in.switchBuffer(in.stored)
	in.savedViewport = nil
	in.marked = nil
	setSpacingSelections(in.state, in.original, in.primary)
	if in.refreshSlash != nil {
		in.refreshSlash()
	}
}

func (in *textInput) ReplaceText(r *ui.TextInputRange, s string) {
	if s != "" && in.onKeySound != nil {
		in.onKeySound(keySoundForText(s))
	}
	a, z := in.target(r)
	if r == nil && in.marked == nil && in.writeKey != nil && (s == " " || s == "\n") && in.writeKey(s) {
		return
	}
	if in.marked != nil {
		in.state.Buffer.Edit(editor.Edit{Start: a, End: z, Text: s})
		at := a + len(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
		in.state.Select(at, at)
		m := in.units(a, at)
		in.marked = &m
		in.commitMarkedText()
		return
	}
	if r != nil {
		in.state.Select(a, z)
	}
	if s != "" {
		if !in.insertSpaced(s) {
			in.state.Insert(s)
		}
		if strings.HasSuffix(s, "/") && in.onSlash != nil {
			in.onSlash()
		}
		return
	}
	if a != z {
		in.state.Buffer.Edit(editor.Edit{Start: a, End: z})
		in.state.Select(a, a)
	}
}

// insertSpaced handles a typing commit only when it needs spaces. The
// editor's regular input path still handles the other typing events.
func (in *textInput) insertSpaced(s string) bool {
	if in.marked != nil || s == "" {
		return false
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	snapshot := in.state.Buffer.Snapshot()
	selections := in.state.Selections()
	primary := slices.Index(selections, in.state.Selection())
	edits := make([]editor.Edit, 0, len(selections))
	delta := 0
	spaced := false
	for i, selection := range selections {
		start, end := selection.Start(), selection.End()
		commit := s
		caret := start + len(s)
		left, _ := utf8.DecodeLastRuneInString(snapshot.Slice(max(0, start-utf8.UTFMax), start))
		right, _ := utf8.DecodeRuneInString(snapshot.Slice(end, min(snapshot.Len(), end+utf8.UTFMax)))
		if hasSpacingBoundary(left, s, right) && (in.inCode == nil || !in.inCode(snapshot.LineOf(start))) {
			before := in.text()
			after := before[:start] + s + before[end:]
			if offsets := spacingOffsets(after, start, caret, true); len(offsets) != 0 {
				commit = insertSpacing(after, start, caret, offsets, &caret)
				spaced = true
			}
		}
		edits = append(edits, editor.Edit{Start: start, End: end, Text: commit})
		selections[i] = editor.Selection{Anchor: caret + delta, Head: caret + delta}
		delta += len(commit) - (end - start)
	}
	if !spaced {
		return false
	}
	in.state.Buffer.Edit(edits...)
	setSpacingSelections(in.state, selections, primary)
	return true
}

func cancelsMarkedText(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputKeyDown {
		return ev.Key == ui.KeyEscape || ev.Mods != 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete)
	}
	if ev.Kind == ui.InputCommand {
		switch ev.Text {
		case "deleteWordLeft", "deleteWordRight", "deleteSubwordLeft", "deleteSubwordRight",
			"deleteToLineStart", "deleteToLineEnd", "deleteLine", "cutToLineEnd":
			return true
		}
	}
	return false
}

func (in *textInput) UnmarkText() {
	if in.marked != nil && in.discardOnUnmark != nil {
		start, _ := in.bytes(*in.marked)
		if in.discardOnUnmark(start) {
			in.cancel()
			return
		}
	}
	in.commitMarkedText()
}

func (in *textInput) commitMarkedText(positions ...*int) {
	if in.marked == nil {
		return
	}
	sel := in.state.Selection()
	before, after := in.stored.String(), in.text()
	start, end := in.bytes(*in.marked)
	if start < end && after != before {
		offsets := spacingOffsets(after, start, end, true)
		if len(offsets) > 0 {
			after = insertSpacing(after, 0, len(after), offsets, append(positions, &sel.Anchor, &sel.Head)...)
		}
	}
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
	in.switchBuffer(in.stored)
	in.savedViewport = nil
	in.marked = nil
	in.state.Select(sel.Anchor, sel.Head)
	if in.refreshSlash != nil {
		in.refreshSlash()
	}
}

// Project a visible source line with the same replacements as the editor.
// Each UTF-16 hit-test position maps back to a byte in the source.
func (in *textInput) lineGeometry(line int) (*ui.TextLayout, []int) {
	layout, mapping, _ := in.projectLine(line, in.state.LineStyles(), in.state.Replacements(), in.quotePads[line], max(1, in.wrapWidth))
	return layout, mapping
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

func (in *textInput) projectLine(line int, styles []editor.LineStyle, replacements []editor.Replacement, pads []editor.Inlay, wrapWidth float32) (*ui.TextLayout, []int, []ui.TextInputRange) {
	font, spans, mapping, synthetic := in.lineSpans(line, styles, replacements, pads)
	return ui.ShapeRichText(spans, font, wrapWidth), mapping, synthetic
}

func (in *textInput) lineSpans(line int, styles []editor.LineStyle, replacements []editor.Replacement, pads []editor.Inlay) (ui.Font, []ui.Span, []int, []ui.TextInputRange) {
	b := in.state.Buffer
	text := b.Snapshot()
	start := text.LineStart(line)
	raw := text.Line(line)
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
	var synthetic []ui.TextInputRange
	if prefix := in.gutters[line]; prefix != "" {
		padStart := len(mapping) - 1
		spans = append(spans, ui.Span{Text: prefix})
		for range ui.UTF16Len(prefix) {
			mapping = append(mapping, start)
		}
		if padEnd := len(mapping) - 1; padEnd > padStart {
			synthetic = append(synthetic, ui.TextInputRange{Start: padStart, End: padEnd})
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
			padStart := len(mapping) - 1
			spans = append(spans, ui.Span{Text: pad.Text})
			for range ui.UTF16Len(pad.Text) {
				mapping = append(mapping, pad.Offset)
			}
			if padEnd := len(mapping) - 1; padEnd > padStart {
				synthetic = append(synthetic, ui.TextInputRange{Start: padStart, End: padEnd})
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
			for i := 1; i < ui.UTF16Len(r.Text); i++ {
				mapping = append(mapping, a)
			}
			mapping = append(mapping, z)
		default:
			mapping[len(mapping)-1] = z
		}
		pos = z
	}
	literal(pos, end)
	return font, spans, mapping, synthetic
}

// The rich-text shaper and the editor wrap hanging indents and inserted
// padding differently. Use the painted rows for ranges on those lines.
func (in *textInput) usesEditorRows(line int) bool {
	if in.listLines[line] || in.gutters[line] != "" {
		return true
	}
	if len(in.quotePads[line]) == 0 {
		return false
	}
	// Full rows can need no pad, so counting inlays cannot tell us if the
	// quote wrapped. Keep the shaper's visual selection for unwrapped bidi text.
	doc := in.state.Buffer.Snapshot()
	first, _ := in.state.Rect(doc.LineStart(line))
	last, _ := in.state.Rect(doc.LineEnd(line))
	return first.Y != last.Y
}

// lineSelectionRects returns rectangles relative to the text column and the
// first visual row.
func (in *textInput) lineSelectionRects(line, start, end int) []ui.Rect {
	if !in.usesEditorRows(line) {
		layout, mapping, synthetic := in.projectLine(line, in.state.LineStyles(), in.state.Replacements(), in.quotePads[line], max(1, in.wrapWidth))
		lo, hi := sort.SearchInts(mapping, start), min(len(mapping)-1, sort.SearchInts(mapping, end))
		if lo >= hi {
			return nil
		}
		var rects []ui.Rect
		cur := lo
		for _, pad := range synthetic {
			if pad.End <= cur {
				continue
			}
			if pad.Start >= hi {
				break
			}
			if cur < pad.Start {
				rects = append(rects, layout.SelectionRects(ui.TextInputRange{Start: cur, End: pad.Start})...)
			}
			cur = pad.End
		}
		if cur < hi {
			rects = append(rects, layout.SelectionRects(ui.TextInputRange{Start: cur, End: hi})...)
		}
		return rects
	}

	text := in.state.Buffer.Snapshot()
	row, ok := in.state.Rect(text.LineStart(line))
	if !ok {
		return nil
	}
	start, end = max(start, text.LineStart(line)), min(end, text.LineEnd(line))
	if start >= end {
		return nil
	}
	first, _ := in.state.Rect(start)
	last, _ := in.state.Rect(end)
	raw := text.Line(line)
	base := text.LineStart(line)
	var unwrapped *ui.TextLayout
	var mapping []int
	var rects []ui.Rect
	for start < end {
		right := last.X
		next := end
		if first.Y != last.Y {
			// Rect at a soft-wrap boundary belongs to the following row.
			// Locate that boundary, then measure the final glyph or object
			// from the unwrapped projection to get the upstream right edge.
			next = start + sort.Search(end-start, func(i int) bool {
				at := start + i
				for at > start && !utf8.RuneStart(raw[at-base]) {
					at--
				}
				r, _ := in.state.Rect(at)
				return r.Y > first.Y
			})
			_, size := utf8.DecodeLastRuneInString(raw[:next-base])
			prev := next - size
			at, _ := in.state.Rect(prev)
			if unwrapped == nil {
				unwrapped, mapping, _ = in.projectLine(line, in.state.LineStyles(), in.state.Replacements(), nil, 0)
			}
			lo, hi := sort.SearchInts(mapping, prev), sort.SearchInts(mapping, next)
			right = at.X + unwrapped.Caret(hi).X - unwrapped.Caret(lo).X
		}
		if width := max(first.X, right) - min(first.X, right); width > 0 {
			rects = append(rects, ui.Rect{
				X: min(first.X, right) - readingColumnLeft, Y: first.Y - row.Y,
				W: width, H: first.H,
			})
		}
		start = next
		first, _ = in.state.Rect(start)
	}
	return rects
}

// AppKit can ask for geometry immediately after any text or selection change.
func (in *textInput) prepareGeometry() {
	changed := in.layoutDocument != nil && in.layoutDocument()
	in.restoreViewport()
	if !changed {
		return
	}
	// Match the editor's reveal margin when an input callback moves the
	// caret onto a new row, before the view has a chance to scroll to it.
	st := in.state
	h := st.ViewportHeight()
	if caret, ok := st.Rect(st.Cursor()); ok && h > 0 {
		margin := min(writingScrollMargin*float64(st.Font.Size*st.LineHeight), max(0, (h-float64(caret.H))/2))
		top, bottom := float64(caret.Y)-margin, float64(caret.Y+caret.H)+margin
		if top < 0 {
			st.SetScrollY(st.ScrollY() + top)
		} else if bottom > h {
			st.SetScrollY(st.ScrollY() + bottom - h)
		}
	}
}

func (in *textInput) BoundsForRange(r ui.TextInputRange) (ui.Rect, ui.TextInputRange, bool) {
	in.prepareGeometry()
	a, z := in.bytes(r)
	cr, ok := in.state.Rect(a)
	viewH := float32(in.state.ViewportHeight())
	if !ok || viewH <= 0 || cr.Y+cr.H < 0 || cr.Y > viewH {
		return ui.Rect{}, r, false
	}
	if z > a {
		// AppKit wants the first visual row and the portion of the range
		// it covers. At a soft wrap, the boundary caret is on the next row.
		text := in.state.Buffer.Snapshot()
		z = min(z, text.LineEnd(text.LineOf(a)))
		line := text.Slice(a, z)
		if end, ok := in.state.Rect(z); !ok || end.Y != cr.Y {
			n := sort.Search(ui.UTF16Len(line)+1, func(i int) bool {
				r, ok := in.state.Rect(a + ui.UTF16ByteOffset(line, i))
				return !ok || r.Y > cr.Y
			})
			z = a + ui.UTF16ByteOffset(line, max(0, n-1))
		}
		if end, ok := in.state.Rect(z); ok && z > a {
			cr.W = max(1, end.X-cr.X, cr.X-end.X)
			cr.X = min(cr.X, end.X)
		}
	}
	return cr, in.units(a, z), true
}

func (in *textInput) lineAt(y float64) int {
	return max(0, sort.Search(in.state.Buffer.LineCount(), func(i int) bool {
		return in.state.LineTop(i) > y
	})-1)
}

func (in *textInput) IndexForPoint(point ui.Point) (int, bool) {
	in.prepareGeometry()
	line := in.lineAt(float64(point.Y) + in.state.ScrollY())
	lay, m := in.lineGeometry(line)
	start, ok := in.state.Rect(in.state.Buffer.Offset(editor.Pos{Line: line}))
	if !ok {
		return 0, false
	}
	if in.usesEditorRows(line) {
		best := ui.Point{X: float32(math.Inf(1)), Y: float32(math.Inf(1))}
		offset := m[0]
		for i, at := range m {
			if i > 0 && at == m[i-1] {
				continue
			}
			r, ok := in.state.Rect(at)
			if !ok {
				continue
			}
			dy := max(0, r.Y-point.Y, point.Y-(r.Y+r.H))
			dx := float32(math.Abs(float64(point.X - r.X)))
			if dy < best.Y || dy == best.Y && dx < best.X {
				best, offset = ui.Point{X: dx, Y: dy}, at
			}
		}
		return in.units(offset, offset).Start, true
	}
	pos := lay.IndexAt(ui.Point{X: point.X - 8, Y: point.Y - start.Y})
	return in.units(m[min(pos, len(m)-1)], m[min(pos, len(m)-1)]).Start, true
}
