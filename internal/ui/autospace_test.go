package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestLiveCJKSpacing(t *testing.T) {
	for _, tc := range []struct {
		name, before, insert, want string
	}{
		{"after Han", "需要|", "Apple", "需要 Apple|"},
		{"after Latin", "Apple|", "开发者", "Apple 开发者|"},
		{"acronym", "多|", "OS", "多 OS|"},
		{"digit between Han", "第|次", "3", "第 3| 次"},
		{"after digits", "99|", "元", "99 元|"},
		{"before Han", "|开发者", "Apple", "Apple| 开发者"},
		{"internal", "|", "需要Apple", "需要 Apple|"},
		{"existing whitespace", "多 |", "OS", "多 OS|"},
		{"ASCII punctuation", "|", "99$ v1.0 macOS foo_bar", "99$ v1.0 macOS foo_bar|"},
		{"CJK punctuation", "|", "多（OS），Apple。", "多（OS），Apple。|"},
		{"emphasis", "**|**", "多OS", "**多 OS|**"},
		{"fenced code", "```go\n多|\n```", "OS", "```go\n多OS|\n```"},
		{"indented code", "    多|", "OS", "    多OS|"},
		{"inline code", "run `多|` now", "OS", "run `多OS|` now"},
		{"unfinished inline code", "run `多|\n\nnext", "OS", "run `多OS|\n\nnext"},
		{"raw URL", "https://example.com/中文|", "a", "https://example.com/中文a|"},
		{"URL before suffix", "https://example.com/|a", "中文", "https://example.com/中文|a"},
		{"link destination", "[多 OS](relative/中文|)", "a", "[多 OS](relative/中文a|)"},
		{"unfinished link destination", "[多 OS](relative/中文|\n\nnext", "a", "[多 OS](relative/中文a|\n\nnext"},
		{"HTML attribute", "x <span title=\"多|\">text</span>", "OS", "x <span title=\"多OS|\">text</span>"},
		{"unfinished HTML attribute", "x <span title=\"多|", "OS", "x <span title=\"多OS|"},
		{"underline", "x <u>多|</u>", "OS", "x <u>多OS|</u>"},
		{"after HTML break", "x<br>第|", "3次", "x<br>第 3 次|"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPage(strings.Replace(tc.before, "|", "", 1))
			at := strings.IndexByte(tc.before, '|')
			p.state.Select(at, at)
			p.inputMethod.ReplaceText(nil, tc.insert)
			raw := p.state.Buffer.String()
			at = p.state.Cursor()
			if got := raw[:at] + "|" + raw[at:]; got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCJKSpacingCommitAndBackspace(t *testing.T) {
	a, tt := writingTest(t, "")
	tt.Type("第")
	tt.Type("3")
	tt.Compose("ci", 2)
	if got := a.page.inputMethod.stored.String(); got != "第 3" {
		t.Fatalf("pre-edit changed saved text to %q", got)
	}
	tt.Type("次")
	if a.text != "第 3 次" {
		t.Fatalf("commit produced %q", a.text)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyBackspace)
	if a.text != "第 3次" {
		t.Fatalf("backspace produced %q", a.text)
	}

	p := newPage("开发者")
	p.inputMethod.SetMarkedText(nil, "Apple", ui.TextInputRange{Start: 5, End: 5})
	p.inputMethod.UnmarkText()
	if got := p.state.Buffer.String(); got != "Apple 开发者" || p.state.Cursor() != 5 {
		t.Fatalf("unmark produced %q with caret %d", got, p.state.Cursor())
	}
}

func TestFormatCJKSpacingCommand(t *testing.T) {
	const source = "# 第3次\n\n**多OS** _多OS_ ~~多OS~~ 中文A，Apple。 `多OS` 多  OS\n\n" +
		"[多OS](https://example.com/中文a) ![多OS](images/中文a.png) https://example.com/中文a mailto:中文a@example.com\n\n" +
		"文字<br/>第3次 <u>多OS</u> <span title=\"多OS\">第3次</span>\n\n" +
		"```go\n多OS\n```\n\n    多OS\n\n> ```\n> 多OS\n> ```\n\n" +
		"| 多OS | `多OS` |\n| --- | --- |\n| 第3次 | [多OS](中文a) |\n"
	const want = "# 第 3 次\n\n**多 OS** _多 OS_ ~~多 OS~~ 中文 A，Apple。 `多OS` 多  OS\n\n" +
		"[多 OS](https://example.com/中文a) ![多 OS](images/中文a.png) https://example.com/中文a mailto:中文a@example.com\n\n" +
		"文字<br/>第 3 次 <u>多OS</u> <span title=\"多OS\">第 3 次</span>\n\n" +
		"```go\n多OS\n```\n\n    多OS\n\n> ```\n> 多OS\n> ```\n\n" +
		"| 多 OS | `多OS` |\n| --- | --- |\n| 第 3 次 | [多 OS](中文a) |\n"
	a, tt := writingTest(t, source)
	tt.Key(commandKey(), ui.KeyK)
	tt.Type("中英文空格")
	tt.Key(0, ui.KeyEnter)
	if a.text != want {
		t.Fatalf("formatted note:\n%s\nwant:\n%s", a.text, want)
	}
	if offsets := spacingOffsets(a.text, 0, len(a.text), false); len(offsets) != 0 {
		t.Fatalf("formatting is not idempotent: %v", offsets)
	}
	tt.Key(commandKey(), ui.KeyZ)
	if a.text != source {
		t.Fatalf("undo produced:\n%s", a.text)
	}
}

func TestTableCellCJKSpacing(t *testing.T) {
	const source = "| 开发者 |\n| --- |\n"
	a, tt := writingTest(t, source)
	if err := tt.Click("开发者"); err != nil {
		t.Fatal(err)
	}
	tt.Key(commandKey(), ui.KeyLeft)
	tt.Type("Apple")
	tt.Type("A")
	if a.text != "| AppleA 开发者 |\n| --- |\n" {
		t.Fatalf("cell typing or caret: %q", a.text)
	}
	tt.Command("undo")
	if a.text != "| Apple 开发者 |\n| --- |\n" {
		t.Fatalf("second commit undo: %q", a.text)
	}
	tt.Command("undo")
	if a.text != source {
		t.Fatalf("cell undo: %q", a.text)
	}
	tt.Compose("duo", 3)
	if a.text != source {
		t.Fatalf("cell pre-edit: %q", a.text)
	}
	tt.Type("多OS")
	if a.text != "| 多 OS 开发者 |\n| --- |\n" {
		t.Fatalf("cell commit: %q", a.text)
	}
}

func TestCJKSpacingKeepsReferenceKeysAndTableBoundaries(t *testing.T) {
	const source = "[多OS] [多OS][] [多OS][ref] [**多OS**](target)\n\n" +
		"[多OS]: target\n[ref]: other\n\n" +
		"|URL|Name|\n|---|---|\n|https://example.com/中文a|多OS|\n"
	const want = "[多OS] [多OS][] [多OS][ref] [**多 OS**](target)\n\n" +
		"[多OS]: target\n[ref]: other\n\n" +
		"|URL|Name|\n|---|---|\n|https://example.com/中文a|多 OS|\n"
	offsets := spacingOffsets(source, 0, len(source), false)
	if got := insertSpacing(source, 0, len(source), offsets); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestCJKSpacingLeavesPastedTextLiteral(t *testing.T) {
	const pasted = "path/中文a"
	for _, command := range []string{"paste", "pasteAndMatchStyle"} {
		t.Run(command, func(t *testing.T) {
			a, tt := writingTest(t, "多")
			a.page.state.Select(len("多"), len("多"))
			tt.SetClipboard(pasted)
			tt.Command(command)
			if a.text != "多"+pasted {
				t.Fatalf("note paste: %q", a.text)
			}
			b, table := writingTest(t, "| 多 |\n| --- |\n")
			if err := table.Click("多"); err != nil {
				t.Fatal(err)
			}
			table.Key(commandKey(), ui.KeyLeft)
			table.SetClipboard(pasted)
			table.Command(command)
			if b.text != "| "+pasted+"多 |\n| --- |\n" {
				t.Fatalf("table paste: %q", b.text)
			}
		})
	}
}

func TestCJKSpacingTableCellMarkdown(t *testing.T) {
	const source = "| Item |\n| --- |\n"
	a, tt := writingTest(t, source)
	if err := tt.Click("Item"); err != nil {
		t.Fatal(err)
	}
	tt.Key(commandKey(), ui.KeyA)
	tt.Type("第3次<br>`多OS` [**多OS**](中文a) https://example.com/中文a")
	const want = "| 第 3 次<br>`多OS` [**多 OS**](中文a) https://example.com/中文a |\n| --- |\n"
	if a.text != want {
		t.Fatalf("table Markdown: %q", a.text)
	}
}
