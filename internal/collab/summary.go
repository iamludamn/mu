package collab

import (
	"fmt"
	"strings"
	"unicode/utf8"

	diff3 "github.com/epiclabs-io/diff3"
)

// SummarizeDiff produces a concise, deterministic Chinese summary (<= SummaryMaxRunes)
// describing what changed between before and after when an external FS edit has no summary.
func SummarizeDiff(before, after string) string {
	if before == after {
		return DefaultSummary
	}
	if strings.TrimSpace(before) == "" {
		added := countContentLines(after)
		if added <= 0 {
			return "新建了这篇笔记"
		}
		return NormalizeSummary(fmt.Sprintf("新建了这篇笔记（+%d 行）", added))
	}
	if strings.TrimSpace(after) == "" {
		removed := countContentLines(before)
		if removed <= 0 {
			return "清空了正文"
		}
		return NormalizeSummary(fmt.Sprintf("清空了正文（-%d 行）", removed))
	}

	beforeLines := splitLines(before)
	afterLines := splitLines(after)
	beforeHeadings := lineHeadings(beforeLines)
	afterHeadings := lineHeadings(afterLines)

	var (
		added, removed, hunks int
		bi, ai                int
		sections              []string
		seenSection           = make(map[string]bool)
	)
	addSection := func(h string) {
		if h == "" || seenSection[h] {
			return
		}
		seenSection[h] = true
		sections = append(sections, h)
	}

	for _, run := range diff3.DiffComm(beforeLines, afterLines) {
		bi += len(run.Common)
		ai += len(run.Common)
		if len(run.File1) == 0 && len(run.File2) == 0 {
			continue
		}
		hunks++
		removed += len(run.File1)
		added += len(run.File2)

		// Prefer headings explicitly added/changed inside the hunk, then fall back
		// to the enclosing heading in after (or before if purely deleted).
		foundInHunk := false
		for k := 0; k < len(run.File2); k++ {
			if h := parseHeading(run.File2[k]); h != "" {
				addSection(h)
				foundInHunk = true
			}
		}
		if !foundInHunk {
			for k := 0; k < len(run.File1); k++ {
				if h := parseHeading(run.File1[k]); h != "" {
					addSection(h)
					foundInHunk = true
				}
			}
		}
		if !foundInHunk {
			if len(run.File2) > 0 && ai < len(afterHeadings) {
				addSection(afterHeadings[ai])
			} else if len(run.File1) > 0 && bi < len(beforeHeadings) {
				addSection(beforeHeadings[bi])
			} else if ai > 0 && ai-1 < len(afterHeadings) {
				addSection(afterHeadings[ai-1])
			}
		}

		bi += len(run.File1)
		ai += len(run.File2)
	}

	if hunks == 0 {
		return DefaultSummary
	}

	delta := formatLineDelta(added, removed)
	verb := "修改"
	if added > 0 && removed == 0 {
		verb = "补充"
	} else if removed > 0 && added == 0 {
		verb = "删减"
	}

	if len(sections) == 1 {
		title := truncateRunes(sections[0], 18)
		return NormalizeSummary(fmt.Sprintf("%s「%s」（%s）", verb, title, delta))
	}
	if len(sections) > 1 {
		title := truncateRunes(sections[0], 14)
		return NormalizeSummary(fmt.Sprintf("%s「%s」等 %d 处（%s）", verb, title, len(sections), delta))
	}
	if added > 0 && removed == 0 {
		return NormalizeSummary(fmt.Sprintf("新增了 %d 行", added))
	}
	if removed > 0 && added == 0 {
		return NormalizeSummary(fmt.Sprintf("删减了 %d 行", removed))
	}
	return NormalizeSummary(fmt.Sprintf("修改了 %d 处（%s）", hunks, delta))
}

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func countContentLines(text string) int {
	n := 0
	for _, line := range splitLines(text) {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func lineHeadings(lines []string) []string {
	out := make([]string, len(lines))
	current := ""
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if !inFence {
			if h := parseHeading(line); h != "" {
				current = h
			}
		}
		out[i] = current
	}
	return out
}

func parseHeading(line string) string {
	trimmed := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trimmed, "#") {
		return ""
	}
	hashes := 0
	for hashes < len(trimmed) && trimmed[hashes] == '#' {
		hashes++
	}
	if hashes == 0 || hashes > 6 || hashes >= len(trimmed) {
		return ""
	}
	if trimmed[hashes] != ' ' && trimmed[hashes] != '\t' {
		return ""
	}
	title := strings.TrimSpace(trimmed[hashes+1:])
	title = strings.TrimRight(title, "# \t")
	return strings.Join(strings.Fields(title), " ")
}

func formatLineDelta(added, removed int) string {
	switch {
	case added > 0 && removed > 0:
		return fmt.Sprintf("+%d/-%d 行", added, removed)
	case added > 0:
		return fmt.Sprintf("+%d 行", added)
	default:
		return fmt.Sprintf("-%d 行", removed)
	}
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes-1 {
			return strings.TrimSpace(s[:i]) + "…"
		}
		count++
	}
	return s
}
