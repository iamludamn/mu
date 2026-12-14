package backend

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/iamludamn/mu/internal/render"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestExportValidation(t *testing.T) {
	t.Setenv("MU_CHROMIUM", "")
	_, _, s := collabServer(t)
	for _, args := range []exportInput{
		{}, {Path: "../outside.md"}, {HTML: "a", Path: "a.md"}, {HTML: "a", Width: new(0)},
		{HTML: "a", Height: new(801)}, {HTML: "a", Block: new(1)}, {HTML: "a", Format: "markdown"},
		{Path: "a.md", Block: new(0)}, {Path: "a.md", Height: new(80)}, {Path: "a.md", Format: "file"},
		{Path: "a.md", Format: "markdown", Block: new(1)}, {HTML: strings.Repeat("a", 65537)},
		{HTML: "<p>hello</p>"},
	} {
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "export_mu_html", Arguments: args})
		if err != nil || !result.IsError {
			t.Fatalf("expected tool error, got %v %v", result, err)
		}
		missing := strings.Contains(result.Content[0].(*mcp.TextContent).Text, "MU_CHROMIUM")
		if missing != (args.HTML == "<p>hello</p>") {
			t.Fatal(result.Content[0])
		}
	}
}

func TestExportNoteAndPreview(t *testing.T) {
	if os.Getenv("MU_CHROMIUM") == "" {
		t.Skip("build the web client and set MU_CHROMIUM to test real PNG output")
	}
	n, _, s := collabServer(t)
	const path = "report.md"
	const html = `<style>@media(max-width:480px){section{display:grid;gap:12px}section div{height:64px}}</style><section><div>一</div><div>二</div><div>三</div></section>`
	const fence = "```mu-html height=96 narrow=96\n" + html + "\n```\n"
	note := "# title\n\n````markdown\n" + fence + "````\n\n" + fence + "\n" + strings.Replace(fence, "narrow=96", "narrow=220", 1)
	rev := callCollab[revisionResult](t, s, "write_note", writeInput{Path: path, Content: note})
	call := func(args exportInput) []mcp.Content {
		t.Helper()
		result, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "export_mu_html", Arguments: args})
		if err != nil || result.IsError {
			t.Fatalf("export failed %v %v", result, err)
		}
		return result.Content
	}
	check := func(c []mcp.Content, h int, filename string) []byte {
		t.Helper()
		var i render.Image
		if err := json.Unmarshal([]byte(c[0].(*mcp.TextContent).Text), &i); err != nil {
			t.Fatal(err)
		}
		img := c[1].(*mcp.ImageContent)
		config, err := png.DecodeConfig(bytes.NewReader(img.Data))
		if err != nil || img.MIMEType != "image/png" || config.Width != 660 || config.Height != 2*max(216, h) || i.Height != h || i.ContentHeight != 216 || i.OverflowY != (h < 216) || i.OverflowX || i.Path != filename || i.PixelsWide != config.Width || i.PixelsHigh != config.Height {
			t.Fatalf("bad image: %+v %v", i, err)
		}
		return img.Data
	}
	inline := check(call(exportInput{HTML: html, Width: new(330), Height: new(96)}), 96, "")
	single := check(call(exportInput{Path: path, Width: new(330), Block: new(2)}), 220, "")
	all := call(exportInput{Path: path, Width: new(330), Format: "markdown"})
	if len(all) != 5 || !strings.Contains(all[0].(*mcp.TextContent).Text, "![Figure 2](images/mu-2.png)") ||
		!bytes.Equal(inline, check(all[1:], 96, "images/mu-1.png")) || !bytes.Equal(single, check(all[3:], 220, "images/mu-2.png")) {
		t.Fatal("unexpected portable Markdown")
	}
	if got, err := n.read(path); err != nil || got.Content != note || got.Revision != rev.Revision {
		t.Fatal("export modified note")
	}
}
