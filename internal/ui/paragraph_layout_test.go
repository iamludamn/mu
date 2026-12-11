package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPlainParagraphReusesFormattingUntilMarkdownChanges(t *testing.T) {
	body := "# A title\n\n> **Earlier** text and `code`.\n\nPlain body"
	app := writingApp(t, body)
	view := ui.NewTester(app.View, 720, 740)
	p := app.page
	p.state.Select(len(body), len(body))
	view.Frame()
	first := p.plainTail
	if first == nil {
		t.Fatal("plain paragraph was not indexed")
	}
	view.Compose("ni", 2)
	view.Type("你")
	if p.plainTail != first || !strings.HasSuffix(p.state.Buffer.String(), "你") ||
		len(p.state.Replacements()) == 0 {
		t.Fatal("typing dropped the existing decorations or composition")
	}
	view.Type(" **bold**")
	if p.plainTail != nil {
		t.Fatal("inline markup reused plain paragraph layout")
	}
	if len(p.state.Replacements()) <= len(first.marks) {
		t.Fatal("new markup did not acquire decorations")
	}
}
