package ui

import (
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/iamludamn/mu/internal/theme"
	"golang.org/x/text/unicode/bidi"
)

type proseStrong struct {
	start, end int
	width      float32
}

func (t *typesetter) strongSpan(v, child parser.Inline, font ui.Font) bool {
	s := t.key.caret
	if t.key.multiCaret || t.key.focused && s.End() >= v.Start && s.Start() <= v.End ||
		child.Start != v.Start+2 || child.End != v.End-2 || child.Text == "" ||
		child.Text != t.text.Slice(child.Start, child.End) || strings.ContainsFunc(child.Text, unicode.IsControl) {
		return false
	}

	strongFont := font
	strongFont.Family = theme.BodyStrongFont()
	strongFont.Weight = theme.BodyStrongWeight
	layout := ui.ShapeText(child.Text, strongFont, 0)
	width, _ := layout.Size()

	// Keep the widget on a short source line whose native editable form
	// also fits, so exposing the underlying text cannot change row count.
	raw := t.text.Line(t.text.LineOf(v.Start))
	if width <= 0 || len(raw) > 256 || strings.ContainsRune(raw, '\t') || width > t.key.width/3 {
		return false
	}
	if strings.ContainsFunc(raw, func(r rune) bool {
		props, _ := bidi.LookupRune(r)
		class := props.Class()
		return class == bidi.R || class == bidi.AL || unicode.Is(unicode.Bidi_Control, r)
	}) {
		return false
	}
	editable := font
	editable.Weight = 700
	lineWidth, _ := ui.ShapeText(raw, editable, 0).Size()
	if lineWidth > t.key.width-32 {
		return false
	}

	t.hide(v.Start, child.Start)
	t.hide(child.End, v.End)
	t.paint.strong = append(t.paint.strong, proseStrong{child.Start, child.End, width})
	base := font.Metrics()
	baseline := layout.Lines()[0].Baseline
	ink := t.scheme.Editor.Tokens[editor.TokenStrong].Color
	t.marks = append(t.marks, editor.Replacement{
		Start: child.Start, End: child.End, Width: width,
		Content: func(_ *ui.Context, e ui.Element, _ editor.Replacement) {
			e.Draw(func(p *ui.Painter, r ui.Rect) {
				y := r.Y + (r.H-base.Ascent-base.Descent)/2 + base.Ascent
				p.TextLayout(layout, r.X, y-baseline, ink)
			})
		},
	})
	return true
}

// Restore native character hit testing before MyGo starts the pointer
// gesture. Keeping the delimiters hidden preserves the visible text origin.
func (p *page) revealStrongAt(x, y float32) {
	if p.last.buffer != p.state.Buffer || p.last.version != p.state.Buffer.Version() {
		return
	}
	for _, span := range p.decoration.strong {
		r, ok := p.state.Rect(span.start)
		if !ok || x < r.X || x > r.X+span.width || y < r.Y || y >= r.Y+r.H {
			continue
		}
		marks := slices.DeleteFunc(slices.Clone(p.state.Replacements()), func(r editor.Replacement) bool {
			return r.Start == span.start && r.End == span.end
		})
		p.state.SetReplacements(marks)
		p.ready = false
		return
	}
}
