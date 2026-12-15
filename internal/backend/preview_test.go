package backend

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func checkPreview(t *testing.T, session *mcp.ClientSession, tools []*mcp.Tool) {
	t.Helper()
	var tool *mcp.Tool
	for _, item := range tools {
		switch item.Name {
		case "read_note", "mu_activity":
			if item.Annotations == nil || !item.Annotations.ReadOnlyHint {
				t.Fatalf("missing read-only hint for %s", item.Name)
			}
		case "mu_comment", "mu_accept_edit", "get_timeline":
			if item.Annotations != nil && item.Annotations.ReadOnlyHint {
				t.Fatalf("misleading read-only hint for %s", item.Name)
			}
		}
		if item.Name == "preview_note" {
			tool = item
		}
	}
	if tool == nil || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Fatal("missing read-only preview")
	}
	const draft = "# 草稿\n\n</script><script>alert('untrusted')</script>"
	checkPreviewResult(t, session, previewInput{Markdown: draft}, previewResult{Markdown: draft})
	for _, input := range []previewInput{{}, {Markdown: "x", Path: "both.md"}, {Path: "../test.md"}, {Markdown: strings.Repeat("x", (128<<10)+1)}} {
		r, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool.Name, Arguments: input})
		if err != nil || !r.IsError {
			t.Fatalf("invalid preview accepted: %v", err)
		}
	}
	if previewHTML() == "" {
		if tool.Meta["ui"] != nil {
			t.Fatal("unbundled builds must not advertise a missing UI")
		}
		return
	}
	ui, ok := tool.Meta["ui"].(map[string]any)
	if !ok || ui["resourceUri"] != previewURI {
		t.Fatalf("preview metadata: %v", tool.Meta)
	}
	r, err := session.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: previewURI})
	if err != nil || len(r.Contents) != 1 {
		t.Fatalf("read UI: %v", err)
	}
	c := r.Contents[0]
	if c.URI != previewURI || c.MIMEType != previewMIME || !strings.Contains(c.Text, "ui/initialize") ||
		strings.Contains(c.Text, draft) || strings.Count(strings.ToLower(c.Text), "</script>") != 1 {
		t.Fatal("invalid preview app resource")
	}
}

func checkPreviewResult(t *testing.T, session *mcp.ClientSession, input previewInput, want previewResult) {
	t.Helper()
	r, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "preview_note", Arguments: input})
	if err != nil || r.IsError || len(r.Content) != 1 || r.Content[0].(*mcp.TextContent).Text != want.Markdown {
		t.Fatalf("preview fallback: %v %v", r, err)
	}
	var got previewResult
	raw, err := json.Marshal(r.StructuredContent)
	if err != nil || json.Unmarshal(raw, &got) != nil || got != want {
		t.Fatalf("preview: %+v want %+v", got, want)
	}
}

func TestPreviewLeavesFeedbackEditable(t *testing.T) {
	n, client, session := collabServer(t)
	const path = "review.md"
	const markdown = "# 试阅"
	rev := callCollab[revisionResult](t, session, "write_note", writeInput{Path: path, Content: markdown})
	comment := collab.New(collab.Event{Kind: collab.KindComment, Author: collab.AuthorUser, Quote: "试阅", Body: "请保留"})
	if _, err := client.PostEvents(t.Context(), n.id, path, []collab.Event{comment}); err != nil {
		t.Fatal(err)
	}
	checkPreviewResult(t, session, previewInput{Path: path}, previewResult{Path: path, Markdown: markdown, Revision: rev.Revision})
	events, err := client.GetEvents(t.Context(), n.id, path)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.ID == comment.ID && event.OpenComment() {
			return
		}
	}
	t.Fatal("preview changed or removed an unread comment")
}

func TestExcerptAndProposedEdit(t *testing.T) {
	_, _, s := collabServer(t)
	const name = "散步.md"
	const prefix = "🌧\r\n石桥\r\n"
	const original = prefix + "石桥\r\n最后一行"
	rev := callCollab[revisionResult](t, s, "write_note", writeInput{Path: name, Content: original})
	checkPreviewResult(t, s, previewInput{Path: name, Quote: "石桥", QuoteStart: 9, Revision: rev.Revision},
		previewResult{Path: name, QuoteStart: 9, Revision: rev.Revision, Markdown: "石桥"})
	for _, in := range []previewInput{
		{Path: name, Quote: "石桥"}, {Path: name, Quote: "路"}, {Path: name, Quote: "最后一行", QuoteStart: 2},
		{Path: name, Quote: "石桥", QuoteStart: 2}, {Path: name, QuoteStart: 9},
		{Path: name, Quote: "最后一行", Revision: "old"}, {Markdown: original, Quote: "石桥"}, {Markdown: original, DisplayMode: "window"},
	} {
		if r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "preview_note", Arguments: in}); err != nil || !r.IsError {
			t.Fatalf("invalid quote accepted: %+v %v", in, err)
		}
	}
	revised := prefix + "旧书店\r\n最后一行"
	partial := proposalInput{Path: name, Revision: rev.Revision, Quote: "石桥", QuoteStart: 9, Replacement: new("旧书店"), Summary: "  修改地点  "}
	full := proposalInput{Path: name, Revision: rev.Revision, Content: &revised, Summary: "修改地点"}
	for _, in := range []proposalInput{partial, full} {
		got := callCollab[proposalResult](t, s, "propose_edit", in)
		want := proposalResult{Path: name, Revision: rev.Revision, Summary: "修改地点", Before: original, After: revised}
		if in.Replacement != nil {
			want.QuoteStart, want.Before, want.After = 9, "石桥", "旧书店"
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected proposal: %+v", got)
		}
	}
	partial.Replacement = new("")
	if got := callCollab[proposalResult](t, s, "propose_edit", partial); got.After != "" || got.QuoteStart != 9 {
		t.Fatalf("explicit deletion: %+v", got)
	}
	for _, mutate := range []func(*proposalInput){
		func(i *proposalInput) { i.Revision = "stale" }, func(i *proposalInput) { i.Revision = "" }, func(i *proposalInput) { i.Summary = "  " },
		func(i *proposalInput) { i.QuoteStart = 0 }, func(i *proposalInput) { i.QuoteStart = -1 }, func(i *proposalInput) { i.Quote = "missing" },
		func(i *proposalInput) { i.Content = &revised }, func(i *proposalInput) { i.Replacement = nil },
		func(i *proposalInput) { i.Replacement = new("石桥") }, func(i *proposalInput) { i.Replacement = new(strings.Repeat("x", previewLimit+1)) },
	} {
		input := partial
		mutate(&input)
		if r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "propose_edit", Arguments: input}); err != nil || !r.IsError {
			t.Fatalf("invalid proposal accepted: %+v %v", input, err)
		}
	}
	tl := callCollab[timelineResult](t, s, "get_timeline", timelineInput{Path: name, SinceID: rev.EventID})
	if tl.Revision != rev.Revision || tl.Content != original || len(tl.Events) > 0 {
		t.Fatalf("review wrote the note or timeline: %+v", tl)
	}
}

func TestReaderEditsAndComments(t *testing.T) {
	_, _, s := collabServer(t)
	rejected := func(name string, in any) {
		t.Helper()
		r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil || !r.IsError {
			t.Fatalf("accepted invalid %s: %+v %v", name, in, err)
		}
	}
	const name = "随笔/雨后.md"
	const text = "🌦\r\n河边\r\n石桥"
	rejected("mu_save", appSaveInput{Path: "a/b/new.md", Content: text})
	base := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: name, Content: text})
	rejected("mu_save", appSaveInput{Path: name, Content: "collision"})
	rejected("mu_save", appSaveInput{Path: name, Revision: "stale", Content: "stale"})
	rejected("mu_activity", pathInput{Path: "absent.md"})
	input := appCommentInput{Path: name, Revision: base.Revision, Quote: "石桥", QuoteStart: 1, Body: "修改"}
	rejected("mu_comment", input)
	input.QuoteStart = collab.QuoteStart("🌦\n河边\n")
	comment := callCollab[commentResult](t, s, "mu_comment", input).Event
	rejected("mu_comment", input)
	input.ID = comment.ID
	input.Body = "保留"
	updated := callCollab[commentResult](t, s, "mu_comment", input).Event
	if updated.Version != 1 || updated.ID != comment.ID || updated.Author != collab.AuthorUser {
		t.Fatalf("updated: %+v", updated)
	}
	rejected("mu_comment", input)
	current := callCollab[revisionResult](t, s, "mu_save", appSaveInput{Path: name, Revision: base.Revision, Content: text + "。"})
	input.Version = updated.Version
	input.Body = "old revision"
	rejected("mu_comment", input)
	activity := callCollab[eventList](t, s, "mu_activity", pathInput{Path: name})
	if len(activity.Events) != 1 || !activity.Events[0].OpenComment() || activity.Events[0].Body != "保留" {
		t.Fatalf("unexpected activity: %+v", activity)
	}
	read := callCollab[timelineResult](t, s, "get_timeline", timelineInput{Path: name})
	if read.Content != text+"。" || !read.Events[0].Read {
		t.Fatalf("unexpected timeline: %+v", read)
	}
	input.Revision = current.Revision
	rejected("mu_comment", input)
}
