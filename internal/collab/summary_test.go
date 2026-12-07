package collab

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSummarizeDiff(t *testing.T) {
	tests := []struct {
		name     string
		before   string
		after    string
		contains []string
	}{
		{
			name:     "new note",
			before:   "",
			after:    "# 新计划\n\n第一段。\n第二段。\n",
			contains: []string{"新建", "+3 行"},
		},
		{
			name:     "single section modify",
			before:   "# 标题\n\n## 架构\n旧内容\n\n## 其他\n不变\n",
			after:    "# 标题\n\n## 架构\n新内容一\n新内容二\n\n## 其他\n不变\n",
			contains: []string{"修改", "「架构」", "+2/-1 行"},
		},
		{
			name:     "single section append",
			before:   "# 标题\n\n## 架构\n已有内容\n",
			after:    "# 标题\n\n## 架构\n已有内容\n新增说明\n",
			contains: []string{"补充", "「架构」", "+1 行"},
		},
		{
			name:     "single section delete",
			before:   "# 标题\n\n## 架构\n保留\n多余\n",
			after:    "# 标题\n\n## 架构\n保留\n",
			contains: []string{"删减", "「架构」", "-1 行"},
		},
		{
			name:     "multi section",
			before:   "# 标题\n\n## 背景\n旧背景\n\n## 结论\n旧结论\n",
			after:    "# 标题\n\n## 背景\n新背景\n\n## 结论\n新结论\n",
			contains: []string{"修改", "「背景」", "等 2 处"},
		},
		{
			name:     "no headings modify",
			before:   "第一段。\n第二段。\n",
			after:    "第一段改写。\n第二段。\n第三段。\n",
			contains: []string{"修改了 2 处", "+2/-1 行"},
		},
		{
			name:     "code fence hash not treated as heading",
			before:   "# 文档\n\n```bash\n# comment\necho hi\n```\n",
			after:    "# 文档\n\n```bash\n# comment\necho hello\n```\n",
			contains: []string{"「文档」"},
		},
		{
			name:     "long heading truncated within limit",
			before:   "## 这是一个非常非常非常长而且包含很多细节的中文标题名称测试\n旧\n",
			after:    "## 这是一个非常非常非常长而且包含很多细节的中文标题名称测试\n新\n",
			contains: []string{"…", "+1/-1 行"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SummarizeDiff(tc.before, tc.after)
			if utf8.RuneCountInString(got) > SummaryMaxRunes {
				t.Fatalf("summary too long (%d runes): %q", utf8.RuneCountInString(got), got)
			}
			for _, sub := range tc.contains {
				if !strings.Contains(got, sub) {
					t.Fatalf("SummarizeDiff() = %q, want substring %q", got, sub)
				}
			}
		})
	}
}
