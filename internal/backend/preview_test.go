package backend

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func checkPreview(t *testing.T, session *mcp.ClientSession, tools []*mcp.Tool) {
	t.Helper()
	var tool *mcp.Tool
	for _, item := range tools {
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
