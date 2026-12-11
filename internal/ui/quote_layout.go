package ui

import (
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type quoteLineLayout struct {
	font  ui.Font
	width float32
	spans []ui.Span
	rows  []ui.TextLine
}

// Inlays take part in the editor's own drawing, pointer hit testing, selection
// and caret motion without adding padding characters to the Markdown buffer.
func (t *typesetter) centerQuotes() {
	in := t.page.inputMethod
	in.quotePads = nil
	if len(t.paint.quotes) == 0 {
		t.page.quoteLayouts = nil
		return
	}
	previous := t.page.quoteLayouts
	layouts := make(map[int]quoteLineLayout, min(len(t.paint.quotes), 1024))
	in.quotePads = make(map[int][]editor.Inlay)
	styles, marks := in.state.LineStyles(), in.state.Replacements()
	// Lists, tables and fenced code keep their own column alignment.
	structured := map[int]bool{}
	for i := 1; i < t.doc.Len(); i++ {
		b := t.doc.Block(i)
		if b.Kind != parser.List && b.Kind != parser.Table && b.Kind != parser.CodeBlock {
			continue
		}
		for parent := b.Parent; parent > 0; parent = t.doc.Block(parent).Parent {
			if t.doc.Block(parent).Kind != parser.Quote {
				continue
			}
			last := t.text.LineOf(b.End)
			if b.Kind == parser.List {
				last = t.page.includePendingContinuation(t.text, last)
			}
			for n := t.text.LineOf(b.Start); n <= last; n++ {
				structured[n] = true
			}
			break
		}
	}
	spaceWidths := map[ui.Font]float32{}
	for _, q := range t.paint.quotes {
		for line := q.first; line <= q.last; line++ {
			if structured[line] {
				continue
			}

			font := in.lineFont(line, styles)
			space, measured := spaceWidths[font]
			if !measured {
				space, _ = ui.ShapeText("\u00a0", font, 0).Size()
				spaceWidths[font] = space
			}
			if space <= 0 {
				continue
			}
			// Leave a space at either edge. The editor also measures the
			// trailing spaces of a wrapped row when deciding what fits.
			font, spans, offsets, _ := in.lineSpans(line, styles, marks, nil)
			width := max(1, in.wrapWidth-2*space)
			cached := previous[line]
			if cached.width != width || cached.font != font || !slices.Equal(cached.spans, spans) {
				cached = quoteLineLayout{font, width, spans, ui.ShapeRichText(spans, font, width).Lines()}
			}
			if len(layouts) < 1024 && len(offsets) <= 4096 {
				layouts[line] = cached
			}
			rows := cached.rows
			trailing := ""
			for i, row := range rows {
				// Center each row within the shared block edges.
				raw := t.text.Slice(offsets[row.Start], offsets[row.End])
				trailingSpaces := len(raw) - len(strings.TrimRight(raw, " "))
				gap := (readingColumnWidth(t.key.width) - row.Rect.W + min(row.Rect.W, float32(trailingSpaces)*space)) / 2
				if row.Start == 0 {
					gap -= inlineCodePad / 2.0
				}
				units := float64(gap / space)
				available := float64((in.wrapWidth - row.Rect.W) / space)
				count := int(min(math.Round(units), math.Floor(available)))
				if i+1 < len(rows) {
					// Rounding up could push the last glyph into the next row.
					count = int(math.Floor(min(units, available)))
				}
				// Fill the previous row with breakable spaces. Nonbreaking
				// padding then stays with the text of the new row.
				padding := trailing + strings.Repeat("\u00a0", max(0, count))
				remainder := in.wrapWidth - row.Rect.W - float32(count)*space
				if i+1 < len(rows) {
					trailing = strings.Repeat(" ", max(0, int(remainder/space)))
				}
				if padding == "" {
					continue
				}
				pad := editor.Inlay{Offset: offsets[row.Start], Text: padding}
				in.quotePads[line] = append(in.quotePads[line], pad)
				t.inlays = append(t.inlays, pad)
			}
		}
	}
	t.page.quoteLayouts = layouts
}
