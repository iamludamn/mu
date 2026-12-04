package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestListContinuationAndNextItem(t *testing.T) {
	for _, tc := range []struct{ source, indent, next string }{
		{"- 河岸", "  ", "- "},
		{"9) 船", "   ", "10) "},
		{"- [x] 完成", "  ", "- [ ] "},
		{"- 大纲\n  + [ ] 第二项", "    ", "  + [ ] "},
		{"> > 12. [X] 归档", "> >     ", "> > 13. [ ] "},
		{"- - 内层", "    ", "  - "},
	} {
		t.Run(tc.source, func(t *testing.T) {
			p := newPage(tc.source)
			p.state.Select(len(tc.source), len(tc.source))
			if !p.continueList() {
				t.Fatal("Shift+Enter did not continue the list")
			}
			p.state.Insert("细节")
			if !p.continueList() {
				t.Fatal("could not continue the second line")
			}
			p.state.Insert("备注")
			if !p.writeKey("\n") {
				t.Fatal("Enter on a continuation did not create a sibling")
			}
			p.state.Insert("下一项")
			want := tc.source + "\n" + tc.indent + "细节\n" + tc.indent + "备注\n" + tc.next + "下一项"
			if got := p.state.Buffer.String(); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			p.markdown.Set(want)
			content := p.markdown.Block(p.markdown.Len() - 1)
			lastItem := p.markdown.Block(content.Parent)
			lineOneItem := -1
			for i := 1; i < p.markdown.Len(); i++ {
				b := p.markdown.Block(i)
				if b.Kind == parser.Item && b.Start < len(tc.source) {
					lineOneItem = i
				}
			}
			if lastItem.Kind != parser.Item || lineOneItem < 0 || p.markdown.Block(lineOneItem).Parent != lastItem.Parent ||
				p.markdown.Block(lineOneItem).End != strings.Index(want, "\n"+tc.next+"下一项") {
				t.Fatal("Markdown did not parse as two siblings with the detail lines in the first item")
			}
		})
	}
}

func TestListContinuationBoundaries(t *testing.T) {
	for _, source := range []string{
		"段落", "```\n- 代码", "- item\n  ```\n  - code", "- > 引用", "- 引用\n  > 文字",
		"- 结束\n\n新段落", "- 项目\n", "- 项目\n\n  ",
	} {
		p := newPage(source)
		p.state.Select(len(source), len(source))
		if p.continueList() {
			t.Fatalf("unexpected list continuation for %q", source)
		}
	}
	p := newPage("- 河岸")
	p.state.Select(1, 1)
	if p.continueList() {
		t.Fatal("split a list marker")
	}
	p.state.Select(len("- 河"), len("- 河岸"))
	if !p.continueList() || p.state.Buffer.String() != "- 河\n  " {
		t.Fatal("single-line selection was not replaced as a single break")
	}
	if !p.writeKey("\n") || p.state.Buffer.String() != "- 河\n- " {
		t.Fatal("Enter on the empty continuation should start the next item")
	}
}

func TestReturnPreservesEmptyFirstListItem(t *testing.T) {
	for _, tc := range []struct{ before, after, label string }{
		{"- ", "- \n- ", "•"},
		{"1. ", "1. \n2. ", "1."},
		{"段落\n\n+ ", "段落\n\n+ \n+ ", "•"},
		{"> 9) ", "> 9) \n> 10) ", "9)"},
		{"- 父项\n  - ", "- 父项\n\n  - \n  - ", "◦"},
	} {
		t.Run(tc.before, func(t *testing.T) {
			a, tt := writingTest(t, tc.before)
			a.page.state.Select(len(tc.before), len(tc.before))
			tt.Key(0, ui.KeyEnter)
			tt.Type("下一项")
			if want := tc.after + "下一项"; a.text != want {
				t.Fatalf("Return produced %q, want %q", a.text, want)
			}
			for _, mark := range a.page.state.Replacements() {
				if mark.Label == tc.label && mark.Start < len(tc.before) {
					return
				}
			}
			t.Fatal("first list marker is missing from the rendered note")
		})
	}
}
