package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestIndentList(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		outdent             bool
	}{
		{"task subtree", "- 父\n- [x] 任|务\n  说明\n  - 子项\n- 末项", "- 父\n  - [x] 任|务\n    说明\n    - 子项\n- 末项", false},
		{"pending continuation", "- A\n- B\n  |", "- A\n  - B\n    |", false},
		{"pending continuation in subtree", "- A\n- B|\n  - C\n    ", "- A\n  - B|\n    - C\n      ", false},
		{"outdent pending continuation", "> - A\n>   - B\n>     |", "> - A\n> - B\n>   |", true},
		{"caret on continuation", "- parent\n- item\n  de|tail", "- parent\n  - item\n    de|tail", false},
		{"outdent subtree", "- 父\n  - [x] 任|务\n    说明\n    - 子项", "- 父\n- [x] 任|务\n  说明\n  - 子项", true},
		{"ordered child", "12. 父\n13. 子|\n14. 后", "12. 父\n    1. 子|\n14. 后", false},
		{"outdent ordered child", "12. 父\n    1. 子|", "12. 父\n13. 子|", true},
		{"append ordered child", "1. first\n   1. sub\n2. second|", "1. first\n   1. sub\n   2. second|", false},
		{"different nested lists", "- top\n  1. entry\n  + next|", "- top\n  1. entry\n     + next|", false},
		{"unrelated preceding block", "- old\n\nparagraph\n\n+ next|", "- old\n\nparagraph\n\n+ next|", false},
		{"mixed marker", "10) main\n- [ ] t|ask", "10) main\n    - [ ] t|ask", false},
		{"quoted list", "> - one\n> - tw|o\n>   > cited\n> - three", "> - one\n>   - tw|o\n>     > cited\n> - three", false},
		{"empty indent", "- one\n- |", "- one\n  - |", false},
		{"empty outdent", "- one\n  - |", "- one\n- |", true},
		{"tab outdent", "- one\n\t- tw|o", "- one\n- tw|o", true},
		{"first item", "- on|e", "- on|e", false},
		{"root outdent", "- on|e", "- on|e", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(tc.before, "|", "", 1)
			want := strings.Replace(tc.after, "|", "", 1)
			p := newPage(src)
			at := strings.IndexByte(tc.before, '|')
			p.state.Select(at, at)
			if !p.indentList(tc.outdent) || p.state.Buffer.String() != want || p.state.Cursor() != strings.IndexByte(tc.after, '|') {
				t.Fatalf("got %q with caret %d, want %q", p.state.Buffer.String(), p.state.Cursor(), tc.after)
			}
			if want != src {
				if !p.state.Run(editor.Undo) || p.state.Buffer.String() != src || p.state.Cursor() != at {
					t.Fatalf("undo returned %q with caret %d", p.state.Buffer.String(), p.state.Cursor())
				}
			}
		})
	}
}

func TestIndentListFromKeyboard(t *testing.T) {
	a, tt := writingTest(t, "- 列表\n- [ ] 子项")
	p := a.page
	at := p.state.Buffer.Len()
	p.state.Select(at, at)
	tt.Key(0, ui.KeyTab)
	if a.text != "- 列表\n  - [ ] 子项" {
		t.Fatalf("Tab produced %q", a.text)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if a.text != "- 列表\n- [ ] 子项" {
		t.Fatalf("Shift+Tab produced %q", a.text)
	}
}

func TestIndentListSelection(t *testing.T) {
	const src = "- A\n- B\n  - detail\n- C\n- D"
	p := newPage(src)
	anchor, head := strings.Index(src, "- D"), strings.Index(src, "B")
	p.state.Select(anchor, head)
	if !p.indentList(false) {
		t.Fatal("multiple sibling items should indent together")
	}
	const want = "- A\n  - B\n    - detail\n  - C\n- D"
	if got := p.state.Buffer.String(); got != want {
		t.Fatalf("indented selection = %q", got)
	}
	if s := p.state.Selection(); s.Anchor != strings.Index(want, "- D") || s.Head != strings.Index(want, "B") {
		t.Fatalf("backward selection moved to %+v", s)
	}
	if !p.state.Run(editor.Undo) || p.state.Buffer.String() != src || p.state.Selection() != (editor.Selection{Anchor: anchor, Head: head}) {
		t.Fatal("undo must restore the items and original selection together")
	}
}

func TestIndentListOutsideItems(t *testing.T) {
	for _, src := range []string{"plain", "```\n- in code\n```", "- one\n  ```\n  - in code\n  ```", "    - indented code"} {
		p := newPage(src)
		at := strings.LastIndexByte(src, '-')
		at = max(0, at)
		p.state.Select(at, at)
		if p.indentList(false) || p.state.Buffer.String() != src {
			t.Fatalf("handled the normal Tab in %q", src)
		}
	}
	p := newPage("- A\n- B")
	p.state.Select(7, 7)
	p.inputMethod.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
	if p.indentList(false) {
		t.Fatal("handled Tab during composition")
	}
}
