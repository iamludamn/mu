package ui

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

const (
	inlineCodeScale  = theme.CodeSize / theme.BodySize
	inlineCodePad    = 4
	inlineCodeRadius = 3
	quotePaddingY    = 12
	listIndent       = 22
)

type typesetter struct {
	page          *page
	doc           *parser.Document
	text          editor.Snapshot
	key           pageLayout
	scheme        theme.Scheme
	follow        func(string, ui.Services)
	marks         []editor.Replacement
	lines         []editor.LineStyle
	inlays        []editor.Inlay
	gutters       map[int]string
	paint         documentPaint
	listLines     map[int]bool
	quotePrefixes map[int]editor.Replacement
	quoteMarks    []editor.Replacement
	quoteStyles   []editor.LineStyle
	listStyles    map[int]editor.LineStyle
	spaceWidths   map[ui.Font]float32
}

func (p *page) typeset(key pageLayout, scheme theme.Scheme, follow func(string, ui.Services)) {
	t := typesetter{page: p, doc: p.markdown, text: p.state.Buffer.Snapshot(), key: key, scheme: scheme, follow: follow, gutters: map[int]string{}}
	t.listLines = make(map[int]bool)
	t.quotePrefixes = make(map[int]editor.Replacement)
	t.spaceWidths = make(map[ui.Font]float32)
	type listItem struct {
		index, ordinal, depth int
		width                 float32
	}
	var items []listItem
	var spacing []editor.Block
	headingStarts, headingEnds := map[int]int{}, map[int]int{}
	heavyStarts, heavyEnds := map[int]parser.Kind{}, map[int]parser.Kind{}
	listBlanks, paragraphBlanks := map[int]bool{}, map[int]bool{}
	addSpacing := func(line int, above bool, height float32) {
		spacing = append(spacing, editor.Block{Line: line, Above: above, Height: height, Content: documentSpacer})
	}
	for i := 1; i < t.doc.Len(); i++ {
		b := t.doc.Block(i)
		first, last := t.text.LineOf(b.Start), t.text.LineOf(b.End)
		if b.Parent == 0 {
			switch b.Kind {
			case parser.Table, parser.CodeBlock, parser.Quote, parser.ThematicBreak:
				heavyStarts[first] = b.Kind
				end := last
				if b.Kind == parser.Quote {
					end = quoteLastLine(t.text, last, 1)
				}
				heavyEnds[end] = b.Kind
			}
		}
		if b.Parent == 0 || b.Kind == parser.Paragraph {
			paragraphBlanks[first-1] = true
		}
		switch b.Kind {
		case parser.Heading:
			if !t.headingCommitted(i, b) {
				continue
			}
			hasText := t.doc.LineCount(i) > 0
			var content string
			var pos int
			if hasText {
				content, pos = t.doc.Line(i, 0)
			}
			setext := hasText && pos == b.Start && last+1 < t.text.LineCount()
			// A newly indented, empty "- " looks like a setext underline
			// until the writer types the first character of the child item.
			if setext && b.Level == 2 && t.doc.Block(b.Parent).Kind == parser.Item && t.editingLine(last+1) &&
				strings.TrimLeft(t.text.Line(last+1), " >\t") == "- " {
				t.inlines(t.doc.Inlines(i), t.page.state.Font)
				continue
			}
			headingStarts[first] = b.Level
			headingEnd := last
			if setext {
				headingEnd++
			}
			headingEnds[headingEnd] = b.Level
			font := ui.Font{Family: theme.ProseFont, Size: theme.HeadingSize[b.Level-1], Weight: 700}
			for line := first; line <= last; line++ {
				t.lines = append(t.lines, editor.LineStyle{Line: line, Font: font, LineHeight: theme.HeadingHeight[b.Level-1] / font.Size})
			}
			if !hasText {
				t.delimiter(b.Start, b.Start+b.Level+1)
			} else {
				t.delimiter(b.Start, min(pos, b.Start+b.Level+1))
				if first == last && pos > b.Start {
					// Only closing hashes and their one separator are markup.
					// Other spaces need their glyph advances for the caret.
					end := pos + len(content)
					suffix := strings.TrimRight(t.text.Slice(end, t.text.LineEnd(first)), " \t")
					hashes := strings.TrimLeft(suffix, " \t")
					if onlyMarker(hashes, "#") {
						t.hide(end+max(0, len(suffix)-len(hashes)-1), end+len(suffix))
					}
				}
			}
			if setext && onlyMarker(strings.TrimLeft(t.text.Line(last+1), " >\t"), "=-") {
				t.foldLine(last + 1)
			}
			t.inlines(t.doc.Inlines(i), font)
		case parser.Paragraph:
			t.inlines(t.doc.Inlines(i), t.page.state.Font)
		case parser.List:
			for line := first + 1; line < last; line++ {
				if t.blankLine(line) {
					listBlanks[line] = true
				}
			}
			ordinal := b.Number
			depth, width := t.listGutter(i, b)
			for child := i + 1; child < b.Next; child = t.doc.Block(child).Next {
				item := t.doc.Block(child)
				line := t.text.LineOf(item.Start)
				if (child != i+1 || depth > 0) && line > 0 && !t.blankLine(line-1) {
					addSpacing(line, true, 4)
				}
				items = append(items, listItem{child, ordinal, depth, width})
				ordinal++
			}
		case parser.Quote:
			t.quote(b, first, last)
		case parser.ThematicBreak:
			if !t.editingLine(first) {
				t.marks = append(t.marks, editor.Replacement{Start: b.Start, End: b.End, Width: readingColumnWidth(key.width), Label: "Horizontal rule", Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
					e.Center().Children(func() { ui.Box(c).FillWidth().Height(1).Background(c.Theme().Border) })
				}})
			}
		case parser.CodeBlock:
			for line := first; line <= last; line++ {
				delete(listBlanks, line)
			}
			t.codeBlock(b, first, last)
			if !b.Fenced {
				addSpacing(first, true, codePaddingY)
				addSpacing(last, false, codePaddingY)
			}
		case parser.Table:
			t.table(i)
			i = b.Next - 1
		}
	}
	// Resolve line fonts before converting gutters to space advances.
	t.listStyles = make(map[int]editor.LineStyle)
	for _, styles := range [][]editor.LineStyle{t.quoteStyles, t.lines} {
		for _, style := range styles {
			t.listStyles[style.Line] = style
		}
	}
	for _, item := range items {
		t.item(item.index, t.doc.Block(item.index), item.ordinal, item.depth, item.width)
	}
	t.marks = append(t.marks, t.quoteMarks...)
	slices.SortStableFunc(t.marks, func(a, b editor.Replacement) int {
		if a.Start != b.Start {
			return cmp.Compare(a.Start, b.Start)
		}
		return cmp.Compare(b.End, a.End)
	})
	p.state.SetReplacements(t.marks)
	for line, level := range headingStarts {
		if line > 0 && !t.blankLine(line-1) {
			gap := headingTightBefore[level-1]
			if headingEnds[line-1] != 0 {
				gap = 12
			}
			addSpacing(line, true, gap)
		}
	}
	lineCount := t.text.LineCount()
	for line, level := range headingEnds {
		if line+1 < lineCount && !t.blankLine(line+1) && headingStarts[line+1] == 0 {
			addSpacing(line, false, headingAfter[level-1])
		}
	}
	for line, kind := range heavyStarts {
		if borderedBlock(kind) && line > 0 && !t.blankLine(line-1) && headingEnds[line-1] == 0 {
			addSpacing(line, true, 12)
		}
	}
	for line, kind := range heavyEnds {
		if borderedBlock(kind) && line+1 < lineCount && !t.blankLine(line+1) && headingStarts[line+1] == 0 && !borderedBlock(heavyStarts[line+1]) {
			addSpacing(line, false, 12)
		}
	}
	t.paragraphSpacing(headingStarts, headingEnds, heavyStarts, heavyEnds, listBlanks, paragraphBlanks)
	p.state.SetLineStyles(append(t.quoteStyles, t.lines...))
	for _, quote := range t.paint.quotes {
		spacing = append(spacing,
			editor.Block{Line: quote.first, Above: true, Height: quotePaddingY, Content: documentSpacer},
			editor.Block{Line: quote.last, Height: quotePaddingY, Content: documentSpacer},
		)
	}
	if !key.touch && t.text.Len() > 0 {
		addSpacing(lineCount-1, false, 96)
	}
	p.state.SetBlocks(spacing)
	p.inputMethod.gutters = t.gutters
	p.inputMethod.listLines = t.listLines
	t.centerQuotes()
	p.state.SetInlays(t.inlays)
	t.paint.ink, t.paint.border = scheme.UI.Text, scheme.UI.Border
	t.paint.quoteColor, t.paint.codeColor = scheme.UI.Text.Alpha(.05), scheme.UI.SurfaceHover
	t.paint.markerInk = scheme.UI.TextMuted
	p.decoration = t.paint
}

// These spacers participate in scrolling and hit testing without adding
// blank lines to the Markdown or increasing the height of each wrapped row.
func documentSpacer(_ *ui.Context, e ui.Element, b editor.Block) {
	e.Height(b.Height)
}

var (
	headingBlankBefore = [...]float32{36, 32, 24, 20, 16, 16}
	headingTightBefore = [...]float32{32, 28, 20, 16, 12, 12}
	headingAfter       = [...]float32{12, 8, 8, 8, 4, 4}
)

func borderedBlock(kind parser.Kind) bool {
	return kind == parser.Table || kind == parser.CodeBlock
}

func (t *typesetter) blankLine(line int) bool {
	return strings.TrimSpace(t.text.Line(line)) == ""
}

func (t *typesetter) headingCommitted(index int, b *parser.Block) bool {
	if t.doc.LineCount(index) > 0 {
		return true
	}
	raw := t.text.Slice(b.Start, t.text.LineEnd(t.text.LineOf(b.Start)))
	return len(raw) > b.Level && (raw[b.Level] == ' ' || raw[b.Level] == '\t')
}

func (t *typesetter) paragraphSpacing(headingStarts, headingEnds map[int]int, heavyStarts, heavyEnds map[int]parser.Kind, listBlanks, paragraphBlanks map[int]bool) {
	previous := -1
	for line := 0; line < t.text.LineCount(); line++ {
		if !t.blankLine(line) {
			previous = line
			continue
		}
		nextHeading, prevHeading := headingStarts[line+1], headingEnds[previous]
		gap := float32(theme.ParagraphGap)
		switch {
		case nextHeading != 0 && prevHeading != 0:
			gap = 12
		case nextHeading != 0:
			gap = headingBlankBefore[nextHeading-1]
		case line == previous+1 && prevHeading != 0:
			gap = headingAfter[prevHeading-1]
		case heavyStarts[line+1] != 0 || heavyEnds[line-1] != 0:
			gap = 20
		case listBlanks[line]:
			gap = 12
		case !paragraphBlanks[line]:
			continue
		}
		t.lines = append(t.lines, editor.LineStyle{Line: line, Font: ui.Font{Size: gap}, LineHeight: 1})
	}
}

func (t *typesetter) quote(b *parser.Block, first, last int) {
	depth := quoteDepth(t.doc, b)
	last = quoteLastLine(t.text, last, depth)
	if depth == 1 {
		t.paint.quotes = append(t.paint.quotes, blockRule{first: first, last: last})
	}
	for line := first; line <= last; line++ {
		at := t.text.LineStart(line)
		raw := t.text.Line(line)
		start, end := quoteMarker(raw, depth)
		if line == first {
			start = b.Start - at
			end = quoteMarkerEnd(raw, start)
		}
		if depth == 1 {
			t.quoteStyles = append(t.quoteStyles, editor.LineStyle{
				Line: line, Font: ui.Font{Family: theme.Mono, Size: theme.CodeSize}, LineHeight: theme.CodeLeading,
			})
		}
		if start < 0 {
			continue
		}
		s := t.key.caret
		if !t.key.focused || s.Start() >= at+end || s.End() < at+start {
			pad := float32(inlineCodePad)
			if depth > 1 {
				pad = 12
			}
			prefix := editor.Replacement{Start: at + start, End: at + end, Width: pad, Content: func(*ui.Context, ui.Element, editor.Replacement) {}}
			t.quotePrefixes[line] = prefix
			t.quoteMarks = append(t.quoteMarks, prefix)
		}
	}
}

func (t *typesetter) codeBlock(b *parser.Block, first, last int) {
	t.paint.boxes = append(t.paint.boxes, blockRule{first: first, last: last, padded: !b.Fenced})
	from, to := first, last
	if b.Fenced {
		from++
		if !b.Open && last > first && closingFence(t.text.Slice(b.Start, t.text.LineEnd(first)), strings.TrimLeft(t.text.Line(last), " >\t")) {
			to--
		}
	}
	digits := len(strconv.Itoa(max(1, to-from+1)))
	for line := first; line <= last; line++ {
		fence := line < from || line > to
		style := editor.LineStyle{Line: line, Font: ui.Font{Family: theme.Mono, Size: theme.CodeSize, Weight: 400}, LineHeight: theme.CodeLeading}
		if fence && !t.editingLine(line) {
			t.hide(t.text.LineStart(line), t.text.LineEnd(line))
			style.Font.Size, style.LineHeight = 12, 1
		} else if !fence {
			label := fmt.Sprintf("  %*d   ", digits, line-from+1)
			t.gutters[line] = label
			t.inlays = append(t.inlays, editor.Inlay{Offset: t.text.LineStart(line), Text: label})
		}
		t.lines = append(t.lines, style)
	}
}

func onlyMarker(line, options string) bool {
	s := strings.TrimSpace(line)
	return s != "" && strings.ContainsRune(options, rune(s[0])) && strings.Trim(s, s[:1]) == ""
}

func closingFence(open, close string) bool {
	open, close = strings.TrimSpace(open), strings.TrimSpace(close)
	if open == "" || close == "" || open[0] != close[0] {
		return false
	}
	mark := open[:1]
	return strings.Trim(close, mark) == "" && len(close) >= len(open)-len(strings.TrimLeft(open, mark))
}

func (t *typesetter) editingLine(line int) bool {
	s := t.key.caret
	return t.key.focused && t.text.LineOf(s.Start()) <= line && line <= t.text.LineOf(s.End())
}

func (t *typesetter) hide(a, z int) {
	if z <= a {
		return
	}
	s := t.key.caret
	if t.key.focused && s.End() > a && s.Start() < z {
		return
	}
	t.marks = append(t.marks, editor.Replacement{Start: a, End: z})
}

// Reveal a structural prefix when the caret is before it. At its other edge
// Backspace removes the prefix explicitly, without joining the previous line.
func (t *typesetter) delimiter(a, z int) {
	if z > a && !(t.key.focused && t.key.caret.Empty() && t.key.caret.Head == a) {
		t.marks = append(t.marks, editor.Replacement{Start: a, End: z})
	}
}

func (t *typesetter) editingPrefix(a, z int) bool {
	s := t.key.caret
	return t.key.focused && s.End() >= a && s.Start() < z
}

// Use actual spaces so MyGo carries the gutter into every soft-wrapped row.
func (t *typesetter) listFont(line int) ui.Font {
	font := t.page.state.Font
	style := t.listStyles[line].Font
	font.Family = cmp.Or(style.Family, font.Family)
	font.Size = cmp.Or(style.Size, font.Size)
	font.Weight = cmp.Or(style.Weight, font.Weight)
	return font
}

func (t *typesetter) listSpace(line int) float32 {
	font := t.listFont(line)
	space, ok := t.spaceWidths[font]
	if !ok {
		space, _ = ui.ShapeText(" ", font, 0).Size()
		t.spaceWidths[font] = space
	}
	return space
}

func (t *typesetter) listSpaces(line int, width float32) int {
	space := t.listSpace(line)
	if space <= 0 {
		return 0
	}
	// MyGo limits hanging indents to half the wrap width. Use the same
	// limit on the first row, including at narrow widths and deep nesting.
	limit := math.Floor(float64(t.page.inputMethod.wrapWidth / (2 * space)))
	return int(min(math.Round(float64(width/space)), limit))
}

func (t *typesetter) listPrefix(line, rail int) (int, float32) {
	t.listLines[line] = true
	if q, ok := t.quotePrefixes[line]; ok && q.End <= rail {
		return t.text.LineStart(line), q.Width
	}
	return rail, 0
}

func (t *typesetter) prefixSpace(a, z, spaces int, label string) {
	if z > a {
		t.marks = append(t.marks, editor.Replacement{Start: a, End: z, Text: strings.Repeat(" ", spaces), Label: label})
	}
}

func (t *typesetter) foldLine(line int) {
	if !t.editingLine(line) {
		t.hide(t.text.LineStart(line), min(t.text.Len(), t.text.LineEnd(line)+1))
	}
}

// Use one gutter per list, including when the displayed numbering crosses
// a digit boundary or the source numbering is wider than its displayed form.
func (t *typesetter) listGutter(index int, list *parser.Block) (depth int, width float32) {
	for parent := list.Parent; parent > 0; parent = t.doc.Block(parent).Parent {
		if t.doc.Block(parent).Kind == parser.Item {
			depth++
		}
	}
	indent := float32(depth * listIndent)
	width = indent + 22
	font := t.page.state.Font
	ordinal := list.Number
	for child := index + 1; child < list.Next; child = t.doc.Block(child).Next {
		item := t.doc.Block(child)
		raw := t.text.Slice(item.Start, t.text.LineEnd(t.text.LineOf(item.Start)))
		cut := strings.IndexAny(raw, " \t")
		if cut >= 1 && listTask(item, raw[cut:]) != parser.NoTask {
			width = max(width, indent+t.key.taskTarget+4)
		}
		if list.Ordered {
			mark := strconv.Itoa(ordinal) + string(item.Marker)
			w, _ := ui.ShapeText(mark, font, 0).Size()
			width = max(width, indent+w+7)
			if cut >= 1 {
				w, _ := ui.ShapeText(raw[:cut+1], font, 0).Size()
				width = max(width, indent+w)
			}
		}
		ordinal++
	}
	return
}

// An unfinished task can still be rendered as a checkbox before it has a body.
func listTask(item *parser.Block, afterMarker string) parser.Task {
	if item.Task != parser.NoTask {
		return item.Task
	}
	switch strings.Trim(afterMarker, " \t") {
	case "[ ]":
		return parser.Unchecked
	case "[x]", "[X]":
		return parser.Checked
	}
	return parser.NoTask
}

func (t *typesetter) item(index int, b *parser.Block, ordinal, depth int, width float32) {
	start := b.Start
	end := t.text.LineEnd(t.text.LineOf(start))
	s := t.text.Slice(start, end)
	if len(s) < 2 {
		return
	}
	cut := strings.IndexAny(s, " \t")
	if cut < 1 {
		return
	}
	task := listTask(b, s[cut:])
	indent := float32(depth * listIndent)
	line := t.text.LineOf(start)
	lineStart := t.text.LineStart(line)
	rail := start
	if strings.Trim(t.text.Slice(lineStart, start), " \t") == "" {
		rail = lineStart
	}
	rail, quoteInset := t.listPrefix(line, rail)
	spaces := t.listSpaces(line, width+quoteInset)
	gutter := float32(spaces) * t.listSpace(line)
	indent = min(indent+quoteInset, max(0, gutter-(width-indent)))
	if task == parser.NoTask {
		stop := start + cut + 1
		mark := s[:cut]
		if b.Ordered {
			mark = strconv.Itoa(ordinal) + string(b.Marker)
		}
		if len(mark) == 1 && strings.ContainsAny(mark, "*+-") {
			mark = "•"
			if depth%2 == 1 {
				mark = "◦"
			}
		}
		t.itemContinuations(index, cut+1, width)
		editing := t.editingPrefix(start, stop)
		if editing {
			// Preserve each source marker character as a separate caret stop
			// while painting the literal syntax over its space advances.
			mark = s[:cut]
			used := 0
			if rail < start {
				used = t.listSpaces(line, indent)
				t.prefixSpace(rail, start, used, "")
			}
			for i := range cut {
				w, _ := ui.ShapeText(mark[:i+1], t.listFont(line), 0).Size()
				next := min(spaces, t.listSpaces(line, indent+w))
				t.prefixSpace(start+i, start+i+1, next-used, "")
				used = next
			}
			t.prefixSpace(stop-1, stop, spaces-used, "")
		} else {
			t.prefixSpace(rail, stop, spaces, mark)
		}
		font := t.page.state.Font
		if editing {
			font = t.listFont(line)
			if rail == start {
				indent = 0
			} else {
				indent = float32(t.listSpaces(line, indent)) * t.listSpace(line)
			}
		}
		t.paint.listMarkers = append(t.paint.listMarkers, listMarker{rail, indent, mark, font, editing})
		return
	}
	at := strings.IndexByte(s, '[')
	if at < 0 || at+2 >= len(s) || s[at+2] != ']' {
		return
	}
	done := task == parser.Checked
	label := "Mark complete"
	if done {
		label = "Mark incomplete"
	}
	p := t.page
	target := t.key.taskTarget
	if target > 20 {
		style := t.listStyles[line]
		style.Line = line
		style.LineHeight = target / t.listFont(line).Size
		t.lines = append(t.lines, style)
	}
	labelStart := at + 3
	if labelStart < len(s) && (s[labelStart] == ' ' || s[labelStart] == '\t') {
		labelStart++
	}
	paddingEnd := len(s) - len(strings.TrimLeft(s[cut:], " \t"))
	t.itemContinuations(index, paddingEnd, width)
	// Anchor the native checkbox at the end of the space gutter and place
	// its hit target over those spaces. A tiny positive width keeps MyGo
	// from giving the anchor a full row-height advance.
	anchor := start + labelStart - 1
	t.prefixSpace(rail, anchor, spaces, "")
	t.marks = append(t.marks, editor.Replacement{Start: anchor, End: anchor + 1, Width: .01, Interactive: true, Label: label,
		Content: func(c *ui.Context, e ui.Element, r editor.Replacement) {
			e.Role(ui.RoleNone).Label("").PassThrough().Children(func() {
				b := ui.ButtonBase(c).Absolute().Left(min(indent, max(0, gutter-target)) - gutter).Top(0).Bottom(0).Width(target).Row().AlignItems(ui.Center).Justify(ui.Start).KeepFocus().Role(ui.RoleCheckBox).Label(label).Checked(done).Cursor(ui.CursorPointer)
				b.Children(func() {
					box := ui.Box(c).Size(15, 15).Radius(3).Center().Border(1, c.Theme().TextMuted)
					if done {
						t := c.Theme()
						box.Border(1, t.Accent).Background(t.Accent).Children(func() { icon(c, checkIcon, 12, t.AccentText) })
					}
				}).OnClick(func() {
					check := r.Start + (start + at + 1 - anchor)
					p.inputMethod.commitMarkedText(&check)
					b := p.state.Buffer
					if check < 1 || check+1 >= b.Len() {
						return
					}
					value := "x"
					switch b.Slice(check-1, check+2) {
					case "[ ]":
					case "[x]", "[X]":
						value = " "
					default:
						return
					}
					b.Edit(editor.Edit{Start: check, End: check + 1, Text: value})
				})
			})
		}})
}

// Replace the source indentation on continuation lines with the same gutter
// as their bullet or checkbox. Source spaces alone are narrower in prose fonts.
func (t *typesetter) itemContinuations(index, markerBytes int, width float32) {
	item := t.doc.Block(index)
	first := t.text.LineOf(item.Start)
	base := item.Start - t.text.LineStart(first)
	raw := t.text.Line(first)
	prefix := raw[:base] + strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		return ' '
	}, raw[base:base+markerBytes])
	align := func(line int) {
		if !strings.HasPrefix(t.text.Line(line), prefix) {
			return
		}
		at := t.text.LineStart(line)
		a, z := at, at+len(prefix)
		if strings.Trim(prefix[:base], " \t") != "" {
			a += base
		}
		rail, quoteInset := t.listPrefix(line, a)
		spaces := t.listSpaces(line, width+quoteInset)
		if t.editingPrefix(a, z) {
			used := min(spaces, t.listSpaces(line, quoteInset))
			t.prefixSpace(rail, a, used, "")
			for off := a; off < z-1; off++ {
				next := min(spaces, used+1)
				t.prefixSpace(off, off+1, next-used, "")
				used = next
			}
			t.prefixSpace(z-1, z, spaces-used, "")
			return
		}
		t.prefixSpace(rail, z, spaces, "")
	}
	lastLine := t.text.LineOf(item.End)
	endsInList := false
	for i := index + 1; i < item.Next; i = t.doc.Block(i).Next {
		child := t.doc.Block(i)
		endsInList = child.Kind == parser.List && t.text.LineOf(child.End) == lastLine
		if child.Kind != parser.Paragraph {
			continue
		}
		last := t.text.LineOf(child.End)
		for line := max(first+1, t.text.LineOf(child.Start)); line <= last; line++ {
			align(line)
		}
	}
	// The parser omits trailing blank lines, including the one just created.
	// Let the nested list supply its own gutter on deeper continuations.
	for line := lastLine + 1; line < t.text.LineCount(); line++ {
		extra, matches := strings.CutPrefix(t.text.Line(line), prefix)
		if !matches || (endsInList && extra != "") || strings.Trim(extra, " \t") != "" {
			break
		}
		align(line)
	}
}

func (t *typesetter) inlines(in []parser.Inline, font ui.Font) {
	var under []parser.Inline
	for k := 0; k < len(in); k++ {
		v := in[k]
		switch v.Kind {
		case parser.Text:
			if raw := t.text.Slice(v.Start, v.End); raw != v.Text {
				t.literalEscapes(raw, v.Start)
			}
		case parser.FootnoteRef:
			if def, ok := t.doc.Footnote(v.Text); ok && !(t.key.focused && t.key.caret.End() >= v.Start && t.key.caret.Start() <= v.End) {
				pos := t.doc.Block(def).Start
				p := t.page
				w, _ := ui.ShapeText(v.Text, ui.Font{Family: theme.Mono, Size: 11}, 0).Size()
				t.marks = append(t.marks, editor.Replacement{Start: v.Start, End: v.End, Width: w + 5, Interactive: true, Label: "Footnote " + v.Text,
					Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
						e.Children(func() {
							ui.ButtonBase(c).KeepFocus().Fill().AlignItems(ui.Start).Role(ui.RoleLink).Label("Footnote " + v.Text).Children(func() { mono(c, v.Text).TextColor(c.Theme().Focus) }).
								OnClick(func() {
									p.inputMethod.UnmarkText()
									p.state.Select(pos, pos)
									p.scrollTo(p.state.Buffer.Pos(pos).Line)
									p.input.Focus(c)
								})
						})
					}})
			}
		case parser.HTML:
			switch strings.ToLower(v.Text) {
			case "<u>":
				under = append(under, v)
			case "</u>":
				if len(under) > 0 {
					open := under[len(under)-1]
					under = under[:len(under)-1]
					t.hide(open.Start, open.End)
					t.hide(v.Start, v.End)
					t.paint.marks = append(t.paint.marks, textRule{start: open.End, end: v.Start, under: true})
				}
			}
		case parser.Strikethrough:
			raw := t.text.Slice(v.Start, v.End)
			n := len(raw) - len(strings.TrimLeft(raw, "~"))
			if n > 0 && 2*n < len(raw) {
				t.hide(v.Start, v.Start+n)
				t.hide(v.End-n, v.End)
				t.paint.marks = append(t.paint.marks, textRule{start: v.Start + n, end: v.End - n})
			}
		case parser.Strong, parser.Emphasis, parser.Code:
			if t.text.LineOf(v.Start) != t.text.LineOf(v.End) {
				continue
			}
			run := 1
			if v.Kind == parser.Strong {
				run = 2
			}
			if v.Kind == parser.Code {
				raw := t.text.Slice(v.Start, v.End)
				run = len(raw) - len(strings.TrimLeft(raw, "`"))
				if t.codeSpan(v, font, run) {
					continue
				}
				_, height := ui.ShapeText(v.Text, inlineCodeFont(font), 0).Size()
				t.paint.codeBackgrounds = append(t.paint.codeBackgrounds, codeBackground{
					start: v.Start + run, end: v.End - run, height: height,
				})
			}
			if v.End-v.Start >= 2*run {
				t.hide(v.Start, v.Start+run)
				t.hide(v.End-run, v.End)
			}
		case parser.Image:
			t.picture(v, in[k+1:v.Next])
			k = v.Next - 1
		case parser.Link:
			if v.Next <= k+1 {
				continue
			}
			s := t.key.caret
			if t.key.focused && s.End() >= v.Start && s.Start() <= v.End {
				continue
			}
			label := inlineText(in[k+1 : v.Next])
			if label == "" || t.text.LineOf(v.Start) != t.text.LineOf(v.End) {
				continue
			}
			w, _ := ui.ShapeText(label, font, 0).Size()
			// A long link keeps the editor's normal wrapping and editable source.
			if w > t.key.width-32 {
				continue
			}
			follow := t.follow
			t.marks = append(t.marks, editor.Replacement{Start: v.Start, End: v.End, Width: max(1, w+2), Interactive: true, Label: label,
				Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
					services := c.Services()
					e.Children(func() {
						ui.ButtonBase(c).Fill().Justify(ui.Start).KeepFocus().Role(ui.RoleLink).Label(label).Cursor(ui.CursorPointer).
							Children(func() {
								ui.Text(c, label).Font(font.Family).FontSize(font.Size).FontWeight(font.Weight).SingleLine().TextColor(c.Theme().Focus).Underline()
							}).
							OnClick(func() { follow(v.Dest, services) })
					})
				}})
			k = v.Next - 1
		}
	}
}

func (t *typesetter) literalEscapes(raw string, at int) {
	for i := 0; i+1 < len(raw); i++ {
		c := raw[i+1]
		if raw[i] == '\\' && (c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~') {
			t.hide(at+i, at+i+1)
			i++
			continue
		}
		if raw[i] != '&' {
			continue
		}
		n := strings.IndexByte(raw[i:min(len(raw), i+34)], ';')
		if n < 2 {
			continue
		}
		entity := raw[i : i+n+1]
		if value := html.UnescapeString(entity); value != entity {
			if !t.key.focused || t.key.caret.Start() > at+i+n+1 || t.key.caret.End() < at+i {
				t.marks = append(t.marks, editor.Replacement{Start: at + i, End: at + i + n + 1, Text: value})
			}
			i += n
		}
	}
}

func inlineCodeFont(font ui.Font) ui.Font {
	return ui.Font{Family: theme.Mono, Size: font.Size * inlineCodeScale}
}

func (t *typesetter) codeSpan(v parser.Inline, font ui.Font, run int) bool {
	s := t.key.caret
	if t.key.focused && s.End() >= v.Start && s.Start() <= v.End &&
		(!s.Empty() || v.Start < s.Head && s.Head < v.End) {
		return false
	}
	code := inlineCodeFont(font)
	w, _ := ui.ShapeText(v.Text, code, 0).Size()
	if w+2*inlineCodePad > t.key.width-26 {
		return false
	}
	p := t.page
	t.paint.codePills = append(t.paint.codePills, codePill{start: v.Start, end: v.End})
	t.marks = append(t.marks, editor.Replacement{Start: v.Start, End: v.End, Width: w + 2*inlineCodePad, Label: v.Text, Interactive: true,
		Content: func(c *ui.Context, e ui.Element, r editor.Replacement) {
			e.Center().Children(func() {
				ui.Text(c, v.Text).SingleLine().Font(code.Family).FontSize(code.Size).
					Padding(0, inlineCodePad).Radius(inlineCodeRadius).Background(c.Theme().SurfaceHover).
					KeepFocus().Cursor(ui.CursorText).OnClick(func() {
					at := r.End - run
					p.state.Select(at, at)
					p.input.Focus(c)
					c.Invalidate()
				})
			})
		}})
	return true
}

func inlineText(ins []parser.Inline) string {
	var b strings.Builder
	for _, v := range ins {
		switch v.Kind {
		case parser.Text, parser.Code, parser.Math, parser.Mention, parser.Reference:
			b.WriteString(v.Text)
		case parser.SoftBreak, parser.LineBreak:
			b.WriteByte(' ')
		}
	}
	return b.String()
}
