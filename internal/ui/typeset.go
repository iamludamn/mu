package ui

import (
	"cmp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
)

type typesetter struct {
	page   *page
	doc    *parser.Document
	text   editor.Snapshot
	key    pageLayout
	c      *ui.Context
	scheme theme.Scheme
	follow func(string, ui.Services)
	marks  []editor.Replacement
	lines  []editor.LineStyle
	blocks []editor.LineBackground
	tints  []editor.TextBackground
}

func (p *page) typeset(c *ui.Context, key pageLayout, scheme theme.Scheme, follow func(string, ui.Services)) {
	t := typesetter{page: p, doc: p.markdown, text: p.state.Buffer.Snapshot(), key: key, c: c, scheme: scheme, follow: follow}
	for i := 1; i < t.doc.Len(); i++ {
		b := t.doc.Block(i)
		first, last := t.text.LineOf(b.Start), t.text.LineOf(b.End)
		switch b.Kind {
		case parser.Heading:
			font := ui.Font{Size: [...]float32{32, 23, 19, 17, 16, 15}[b.Level-1], Weight: 700}
			for line := first; line <= last; line++ {
				t.lines = append(t.lines, editor.LineStyle{Line: line, Font: font, LineHeight: 1.4})
			}
			if t.doc.LineCount(i) > 0 {
				content, pos := t.doc.Line(i, 0)
				t.delimiter(b.Start, pos)
				if first == last && strings.Trim(strings.TrimSpace(t.text.Slice(pos+len(content), t.text.LineEnd(first))), "#") == "" {
					t.hide(pos+len(content), t.text.LineEnd(first))
				}
			}
			if t.doc.LineCount(i) > 0 {
				_, at := t.doc.Line(i, 0)
				if at == b.Start && last+1 < t.text.LineCount() && onlyMarker(strings.TrimLeft(t.text.Line(last+1), " >\t"), "=-") {
					t.foldLine(last + 1)
				}
			}
			t.inlines(t.doc.Inlines(i), font)
		case parser.Paragraph:
			t.inlines(t.doc.Inlines(i), ui.Font{Size: theme.BodySize, Weight: 400})
		case parser.Item:
			t.item(b)
		case parser.Quote:
			for line := first; line <= last; line++ {
				s := t.text.Line(line)
				at := strings.Index(s, ">")
				if at >= 0 && strings.TrimSpace(s[:at]) == "" {
					start := t.text.LineStart(line) + at
					t.marks = append(t.marks, editor.Replacement{Start: start, End: start + 1, Text: "▏", Color: scheme.UI.TextMuted})
				}
			}
		case parser.CodeBlock:
			t.blocks = append(t.blocks, editor.LineBackground{First: first, Last: last, Color: scheme.UI.Surface})
			for line := first; line <= last; line++ {
				t.lines = append(t.lines, editor.LineStyle{Line: line, Font: ui.Font{Family: theme.Mono, Size: 13.5}, LineHeight: 1.5})
			}
			if b.Fenced {
				t.foldLine(first)
				if last > first && !b.Open && closingFence(t.text.Slice(b.Start, t.text.LineEnd(first)), strings.TrimLeft(t.text.Line(last), " >\t")) {
					t.foldLine(last)
				}
			}
		case parser.Table:
			t.table(i)
			i = b.Next - 1
		}
	}
	slices.SortStableFunc(t.marks, func(a, b editor.Replacement) int {
		if a.Start != b.Start {
			return cmp.Compare(a.Start, b.Start)
		}
		return cmp.Compare(b.End, a.End)
	})
	p.state.SetReplacements(t.marks)
	p.state.SetLineStyles(t.lines)
	p.state.LineBackgrounds, p.state.TextBackgrounds = t.blocks, t.tints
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
	if t.key.focused && t.key.caret.Empty() && t.key.caret.Head == a {
		return
	}
	t.hide(a, z)
}

func (t *typesetter) foldLine(line int) {
	if !t.editingLine(line) {
		t.hide(t.text.LineStart(line), min(t.text.Len(), t.text.LineEnd(line)+1))
	}
}

func (t *typesetter) item(b *parser.Block) {
	start := b.Start
	end := t.text.LineEnd(t.text.LineOf(start))
	s := t.text.Slice(start, end)
	if len(s) < 2 {
		return
	}
	if b.Task == parser.NoTask {
		if strings.ContainsAny(s[:1], "*+-") {
			t.marks = append(t.marks, editor.Replacement{Start: start, End: start + 1, Text: "•"})
		}
		return
	}
	at := strings.IndexByte(s, '[')
	if at < 0 || at+2 >= len(s) || s[at+2] != ']' {
		return
	}
	done := b.Task == parser.Checked
	label := "标记为完成"
	if done {
		label = "标记为待办"
	}
	p := t.page
	target := float32(20)
	if t.page.touch {
		target = 44
		t.lines = append(t.lines, editor.LineStyle{Line: t.text.LineOf(start), LineHeight: 44.0 / theme.BodySize})
	}
	t.marks = append(t.marks, editor.Replacement{Start: start, End: start + at + 3, Width: target, Interactive: true, Label: label,
		Content: func(c *ui.Context, e ui.Element, r editor.Replacement) {
			e.Children(func() {
				b := ui.ButtonBase(c).Fill().Center().KeepFocus().Role(ui.RoleCheckBox).Label(label).Checked(done).Cursor(ui.CursorPointer)
				b.Children(func() {
					box := ui.Box(c).Size(15, 15).Radius(3).Center().Border(1, c.Theme().TextMuted)
					if done {
						color := c.Theme().Accent
						if c.Theme().Dark {
							color = theme.Blue
						}
						box.Border(1, color).Background(color).Children(func() { icon(c, checkIcon, 12, ui.Hex("#FFFFFF")) })
					}
				}).OnClick(func() {
					value := "x"
					if done {
						value = " "
					}
					p.inputMethod.UnmarkText()
					p.state.Buffer.Edit(editor.Edit{Start: r.End - 2, End: r.End - 1, Text: value})
				})
			})
		}})
}

func (t *typesetter) inlines(in []parser.Inline, font ui.Font) {
	for k := 0; k < len(in); k++ {
		v := in[k]
		switch v.Kind {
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
				t.tints = append(t.tints, editor.TextBackground{Start: v.Start + run, End: v.End - run, Color: t.scheme.UI.SurfaceHover})
			}
			if v.End-v.Start >= 2*run {
				t.hide(v.Start, v.Start+run)
				t.hide(v.End-run, v.End)
			}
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
			w, _ := t.c.MeasureText(0, ui.Span{Text: label, Font: t.scheme.UI.Font, Size: font.Size, Weight: font.Weight})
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
								ui.Text(c, label).FontSize(font.Size).FontWeight(font.Weight).SingleLine().TextColor(theme.Blue)
							}).
							OnClick(func() { follow(v.Dest, services) })
					})
				}})
			k = v.Next - 1
		}
	}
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
