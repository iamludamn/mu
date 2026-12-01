package cloud

import "testing"

func TestMarkdownMergePreservesChangesAroundRepeatedLines(t *testing.T) {
	for _, test := range []struct {
		name, base, local, remote, want string
		clean                           bool
	}{
		{"adjacent replacements", "Beta\nBeta\nBeta\n", "Local\nBeta\nBeta\n", "Beta\nRemote\nBeta\n", "Local\nRemote\nBeta\n", true},
		{"ambiguous deletion", "Beta\nBeta\nBeta\n", "Local\nBeta\nBeta\n", "Beta\nBeta\n", "", false},
		{"ambiguous insertion", "Beta\nBeta\nBeta\n", "Local\nBeta\nBeta\n", "Beta\nRemote\nBeta\nBeta\n", "", false},
		{"different sections", "# One\r\nold\r\n\r\n# Two\r\nold", "# One\r\nA\r\nB\r\n\r\n# Two\r\nold", "# One\r\nold\r\n\r\n# Two\r\n新", "# One\r\nA\r\nB\r\n\r\n# Two\r\n新", true},
		{"concurrent replacement", "old", "mine", "theirs", "", false},
		{"empty ancestor", "", "mine", "theirs", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, versions := range [][2]string{{test.local, test.remote}, {test.remote, test.local}} {
				got, ok := mergeMarkdown(test.base, versions[0], versions[1])
				if got != test.want || ok != test.clean {
					t.Fatalf("got %q, %v; want %q, %v", got, ok, test.want, test.clean)
				}
			}
		})
	}
}
