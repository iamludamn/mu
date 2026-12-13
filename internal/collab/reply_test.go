package collab

import (
	"reflect"
	"testing"
)

func TestPlainAgentReply(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"已按本轮 4 条意见更新大纲：\n\n- **01 Persona / US**：收敛为 `Persona` 与 `US` 两列。\n1. **资源隔离**：保留。", "已按本轮 4 条意见更新大纲：\n\n• 01 Persona / US：收敛为 Persona 与 US 两列。\n1. 资源隔离：保留。"},
		{"## **结果**\n看[**文档**](https://example.org/a_(b)?a=1&b=2)，*英文* 和 ~~旧称~~。", "结果\n看文档 (https://example.org/a_(b)?a=1&b=2)，英文 和 旧称。"},
		{"`**literal**` 和 `a_b * 2`\n\n```go\n  fmt.Print(\"[a](b)\")\n```\n完。", "**literal** 和 a_b * 2\n\n  fmt.Print(\"[a](b)\")\n完。"},
		{"[https://example.org](https://example.org)\n[](/path)", "https://example.org\n/path"},
		{"`first\nsecond`，尺寸 2*3*4", "first\nsecond，尺寸 2*3*4"},
		{"__加粗__，***嵌套***，值为 ``a`b``。", "加粗，嵌套，值为 a`b。"},
	} {
		ev := Event{Kind: KindComment, Author: AuthorAgent, Body: tc.in}
		got := ev.PlainReply()
		if got.Body != tc.want || !got.PlainText || !reflect.DeepEqual(got.PlainReply(), got) {
			t.Errorf("%q: got %q, want %q", tc.in, got.Body, tc.want)
		}
		ev.Author = AuthorUser
		ev.Quote = tc.in
		if !reflect.DeepEqual(ev.PlainReply(), ev) {
			t.Fatal("changed user comment")
		}
	}
	for _, literal := range []string{"a_b_c  2 * 3 * 4，C++、C# / 50%…\n\nhttps://host/a_b?x=1&y=2", "未闭合 ** 和 `，保留 [原文]。", "a ** b, 2**10, *.go, foo_bar, [a+b]"} {
		if got := plainReplyText(literal); got != literal {
			t.Errorf("%q became %q", literal, got)
		}
	}
}
