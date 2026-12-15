package backend

import (
	"context"
	"embed"
	"errors"
	"strings"

	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	previewURI  = "ui://mu/preview.html"
	previewMIME = "text/html;profile=mcp-app"
)

// Like the PNG renderer, the app is bundled by build-web.py. Go-only builds
// keep the text result without advertising a resource they cannot serve.
//
//go:embed preview
var previewFiles embed.FS

func previewHTML() string {
	js, err := previewFiles.ReadFile("preview/app.js")
	if err != nil {
		return ""
	}
	css, err := previewFiles.ReadFile("preview/app.css")
	if err != nil {
		return ""
	}
	shell, err := previewFiles.ReadFile("preview/index.html")
	if err != nil {
		return ""
	}
	return strings.NewReplacer("/*styles*/", string(css), "/*app*/", string(js)).Replace(string(shell))
}

type previewInput struct {
	Path     string `json:"path,omitempty" jsonschema:"Existing Mu note path or share link. Omit when previewing markdown."`
	Markdown string `json:"markdown,omitempty" jsonschema:"Unsaved Markdown to render instead of a note path."`
}

type previewResult struct {
	Markdown string `json:"markdown"`
	Path     string `json:"path,omitempty"`
	Revision string `json:"revision,omitempty"`
}

func (n *Notebook) addPreview(s *mcp.Server, forward mcp.ToolHandler) {
	tool := &mcp.Tool{
		Name:        "preview_note",
		Description: "Show an interactive read-only Mu Markdown preview in chat. Supply exactly one of markdown (draft) or path (existing note), up to 128 KiB. Does not save or mark comments read.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}
	if html := previewHTML(); html != "" {
		tool.Meta = mcp.Meta{"ui": map[string]string{"resourceUri": previewURI}}
		s.AddResource(&mcp.Resource{URI: previewURI, Name: "Mu · Markdown preview", MIMEType: previewMIME},
			func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: previewURI, MIMEType: previewMIME, Text: html}}}, nil
			})
	}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in previewInput) (*mcp.CallToolResult, previewResult, error) {
		var out previewResult
		if (in.Path == "") == (in.Markdown == "") {
			return nil, out, errors.New("provide exactly one of path or markdown")
		}
		if in.Path != "" {
			if err := store.ValidateNotePath(in.Path); err != nil {
				return nil, out, err
			}
			note, err := n.exportNote(ctx, forward, in.Path)
			if err != nil {
				return nil, out, err
			}
			out = previewResult{Path: in.Path, Markdown: note.Content, Revision: note.Revision}
		} else {
			out.Markdown = in.Markdown
		}
		if len(out.Markdown) > 128<<10 {
			return nil, previewResult{}, errors.New("preview up to 128 KiB of Markdown at a time")
		}
		// Never interpolate user data into the executable UI resource.
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out.Markdown}}}, out, nil
	})
}
