package ui

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Handle the paste gesture itself. A text replacement from an input method or
// Paste and Match Style should still replace the selection literally.
func (p *page) pasteLink(ev ui.InputEvent, services ui.Services) bool {
	paste := ev.Kind == ui.InputCommand && ev.Text == "paste" ||
		ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyV && ev.Mods == commandKey()
	if !paste || p.inputMethod.marked != nil {
		return false
	}
	s := p.state.Selection()
	if s.Empty() || len(p.state.Selections()) != 1 {
		return false
	}
	b := p.state.Buffer
	a, z := s.Start(), s.End()
	if b.Pos(a).Line != b.Pos(z).Line {
		return false
	}
	label := b.Slice(a, z)
	if strings.TrimSpace(label) == "" || !p.linkableText(a, z) {
		return false
	}
	// A preceding ! or backslash would turn the opening bracket into an
	// image or literal text.
	if a > 0 && strings.ContainsAny(b.Slice(a-1, a), "!\\") {
		return false
	}
	dest, ok := linkDestination(services.ReadClipboard())
	if !ok {
		return false
	}
	p.state.Insert("[" + linkLabel(label) + "](" + dest + ")")
	return true
}

// linkDestination validates a clipboard URL and encodes it for Markdown.
func linkDestination(dest string) (string, bool) {
	u, err := url.Parse(dest)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		!ui.SafeToOpen(dest) || strings.ContainsAny(dest, "<>\"{}|^\\`") ||
		strings.ContainsFunc(dest, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", false
	}
	// url.Parse validates escapes in the path and fragment but leaves the
	// query untouched.
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return "", false
	}
	// Preserve literal HTML entities in URLs through Markdown decoding.
	if strings.Contains(dest, ";") {
		dest = strings.ReplaceAll(dest, "&", "&amp;")
	}
	if strings.ContainsAny(dest, "()") {
		dest = "<" + dest + ">"
	}
	return dest, true
}

// Only wrap ordinary inline text. The parser includes child text nodes for
// links and images, so skip those subtrees including their destinations.
func (p *page) linkableText(a, z int) bool {
	p.markdown.Set(p.inputMethod.text())
	for i := 1; i < p.markdown.Len(); i++ {
		b := p.markdown.Block(i)
		if b.Start > a {
			break
		}
		if b.End < z {
			continue
		}
		if linkableInline(p.markdown.Inlines(i), a, z) {
			return true
		}
	}
	return false
}

func linkableInline(in []parser.Inline, a, z int) bool {
	for j := 0; j < len(in); j++ {
		v := in[j]
		switch v.Kind {
		case parser.Link, parser.Image:
			j = v.Next - 1
		case parser.Text:
			if v.Start <= a && z <= v.End {
				return true
			}
		}
	}
	return false
}

// Escape brackets that would change the link boundary, keeping Markdown
// escapes already present in the selected source.
func linkLabel(raw string) string {
	var label strings.Builder
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\\':
			label.WriteByte('\\')
			if i+1 < len(raw) {
				i++
			}
		case '[', ']':
			label.WriteByte('\\')
		}
		label.WriteByte(raw[i])
	}
	return label.String()
}
