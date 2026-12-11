package ui

import (
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// An edit within a plain closing paragraph cannot move any earlier Markdown
// decorations. Keep them across typing and marked-text buffer switches.
type paragraphLayout struct {
	prefix  string
	resetAt uint64
	marks   []editor.Replacement
	styles  []editor.LineStyle
	blocks  []editor.Block
	inlays  []editor.Inlay
}

func (p *page) plainLastParagraph(k pageLayout) (int, bool) {
	last := p.markdown.Len() - 1
	if last < 1 {
		return 0, false
	}
	b := p.markdown.Block(last)
	if b.Kind != parser.Paragraph || b.Parent != 0 || b.End != len(p.markdown.Source()) ||
		k.caret.Start() < b.Start || p.markdown.LineCount(last) != 1 {
		return 0, false
	}
	in := p.markdown.Inlines(last)
	return b.Start, len(in) == 1 && in[0].Kind == parser.Text && in[0].Text == p.markdown.Source()[b.Start:]
}

func (l *paragraphLayout) matches(next, previous pageLayout, prefix string) bool {
	if l == nil || l.prefix != prefix {
		return false
	}
	previous.buffer, previous.version, previous.caret = next.buffer, next.version, next.caret
	return previous == next
}

func (l *paragraphLayout) apply(st *editor.State) {
	st.SetReplacements(l.marks)
	st.SetLineStyles(l.styles)
	st.SetBlocks(l.blocks)
	st.SetInlays(l.inlays)
}
