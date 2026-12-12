package backend

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf16"
)

type openUIInput struct {
	Path     string `json:"path" jsonschema:"Workspace-relative Markdown path"`
	Source   string `json:"source" jsonschema:"One OpenUI Lang program with a root assignment and no fences (max 16384 UTF-16 units)."`
	Title    string `json:"title,omitempty" jsonschema:"Optional single-line heading for a new note only."`
	Revision string `json:"revision,omitempty" jsonschema:"Omit to create. To append supply the current revision from read_note."`
	Summary  string `json:"summary,omitempty" jsonschema:"Concise summary for the collaboration timeline (max 60 characters)."`
}

var (
	openUIRoot    = regexp.MustCompile(`(?m)^[ \t]*root[ \t]*=[ \t]*[A-Za-z_]`)
	openUIFence   = regexp.MustCompile("(?m)^[ \t]*(```|~~~)")
	markdownFence = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// A new block appended inside an unfinished code fence would be invisible to Mu.
func hasOpenFence(text string) bool {
	if !strings.Contains(text, "```") && !strings.Contains(text, "~~~") {
		return false
	}
	var fence string
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r", "\n"), "\n") {
		match := markdownFence.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		mark, rest := match[1], line[len(match[0]):]
		if fence == "" {
			if mark[0] == '~' || !strings.Contains(rest, "`") {
				fence = mark
			}
		} else if strings.HasPrefix(mark, fence) && strings.Trim(rest, " \t") == "" {
			fence = ""
		}
	}
	return fence != ""
}

func (n *Notebook) writeOpenUI(in openUIInput) (revisionResult, error) {
	// Check the envelope here. The editor parses the language against the catalog.
	units := 0
	for _, r := range in.Source {
		units += utf16.RuneLen(r)
		if units > 16384 {
			return revisionResult{}, errors.New("OpenUI source exceeds 16384 UTF-16 units")
		}
	}
	source := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(in.Source, "\r\n", "\n"), "\r", "\n"))
	if !openUIRoot.MatchString(source) || openUIFence.MatchString(source) || strings.ContainsRune(source, 0) {
		return revisionResult{}, errors.New("provide OpenUI Lang with a root assignment and no Markdown fences. See get_agui_spec")
	}
	if strings.ContainsAny(in.Title, "\r\n\x00") || in.Revision != "" && in.Title != "" {
		return revisionResult{}, errors.New("title must be a single line and is only for new notes")
	}
	var text string
	if in.Revision != "" {
		note, err := n.read(in.Path)
		if err != nil {
			return revisionResult{}, err
		}
		if note.Revision != in.Revision {
			return revisionResult{}, errStale
		}
		if hasOpenFence(note.Content) {
			return revisionResult{}, errors.New("close the unfinished code fence before appending OpenUI")
		}
		text = note.Content
	} else if title := strings.TrimSpace(in.Title); title != "" {
		text = "# " + title
	}
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	separator := ""
	if text != "" && !strings.HasSuffix(text, newline+newline) {
		separator = newline
		if !strings.HasSuffix(text, newline) {
			separator += newline
		}
	}
	text += separator + "```openui" + newline + strings.ReplaceAll(source, "\n", newline) + newline + "```"
	rev, id, err := n.changeWithEvent(in.Path, in.Revision, &text, &in.Summary)
	return revisionResult{Revision: rev, EventID: id}, err
}
