package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestPasteURLOverSelection(t *testing.T) {
	const before = "阅读 湖畔[散步] 笔记"
	const label = "湖畔[散步]"
	const address = "https://example.org/路(a)?name=x&copy;"
	const after = "阅读 [湖畔\\[散步\\]](<https://example.org/路(a)?name=x&amp;copy;>) 笔记"
	for _, gesture := range []string{"key", "menu"} {
		t.Run(gesture, func(t *testing.T) {
			a, tt := writingTest(t, before)
			start := strings.Index(before, label)
			a.page.state.Select(start+len(label), start)
			tt.SetClipboard(address)
			if gesture == "key" {
				tt.Key(commandKey(), ui.KeyV)
			} else {
				tt.Command("paste")
			}
			if got := a.text; got != after {
				t.Fatalf("paste produced %q", got)
			}
			in := a.page.markdown.Inlines(1)
			if len(in) < 3 || in[1].Kind != parser.Link || in[1].Dest != address || in[2].Text != label {
				t.Fatalf("link changed its label or destination: %#v", in)
			}
			tt.Command("undo")
			sel := a.page.state.Selection()
			if a.text != before || sel.Anchor != start+len(label) || sel.Head != start {
				t.Fatalf("undo produced %q, selection %+v", a.text, sel)
			}
			tt.Command("redo")
			if a.text != after {
				t.Fatalf("redo produced %q", a.text)
			}
		})
	}
}

func TestPasteURLKeepsLiteralContexts(t *testing.T) {
	const address = "https://example.org/"
	for _, tc := range []struct {
		name, doc, selection, clipboard string
	}{
		{"inline code", "例 `word`", "word", address},
		{"fenced code", "```\nword\n```", "word", address},
		{"link label", "[word](https://old.test)", "word", address},
		{"link destination", "[word](https://old.test)", "https://old.test", address},
		{"two lines", "word\ntwo", "word\ntwo", address},
		{"relative URL", "word", "word", "guide.md"},
		{"invalid query escape", "word", "word", "https://example.org?q=%Z"},
		{"backslash", "word", "word", "https://example.org\\@other.example/"},
		{"control", "word", "word", "https://example.org?q=\u0080"},
		{"two URLs", "word", "word", address + "\n" + address},
		{"plain text", "word", "word", "two words"},
		{"no selection", "word", "", address},
		{"unsafe scheme", "word", "word", "javascript:example()"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := writingTest(t, tc.doc)
			at := strings.Index(tc.doc, tc.selection)
			a.page.state.Select(at, at+len(tc.selection))
			tt.SetClipboard(tc.clipboard)
			tt.Command("paste")
			want := tc.doc[:at] + tc.clipboard + tc.doc[at+len(tc.selection):]
			if a.text != want {
				t.Fatalf("paste produced %q, want %q", a.text, want)
			}
		})
	}
}

func TestPasteAndMatchStyleReplacesSelectedProse(t *testing.T) {
	a, tt := writingTest(t, "选中")
	a.page.state.Select(0, len(a.text))
	tt.SetClipboard("https://example.org")
	tt.Command("pasteAndMatchStyle")
	if a.text != "https://example.org" {
		t.Fatalf("plain paste produced %q", a.text)
	}
}

func TestPasteURLDuringComposition(t *testing.T) {
	a, tt := writingTest(t, "草稿")
	a.page.state.Select(0, len(a.text))
	tt.Compose("pinyin", 6)
	a.page.inputMethod.SetTextSelection(ui.TextInputRange{Start: 0, End: 6})
	tt.SetClipboard("https://example.org")
	tt.Command("paste")
	if a.text != "https://example.org" || a.page.inputMethod.marked != nil {
		t.Fatalf("paste during composition produced %q, marked %v", a.text, a.page.inputMethod.marked)
	}
}
