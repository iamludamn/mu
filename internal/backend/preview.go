package backend

import (
	"context"
	"embed"
	"errors"
	"strings"

	"github.com/iamludamn/mu/internal/collab"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	previewLimit = 128 << 10
	previewURI   = "ui://mu/preview.html"
	previewMIME  = "text/html;profile=mcp-app"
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
	DisplayMode string `json:"display_mode,omitempty" jsonschema:"Default inline. Use fullscreen when asked to open the article in Mu. Use pip only on explicit request and only where supported."`
	Quote       string `json:"quote,omitempty" jsonschema:"With path, show only this exact Markdown excerpt. Must be unique unless quote_start is supplied."`
	QuoteStart  int    `json:"quote_start,omitempty" jsonschema:"One-based UTF-16 offset of quote in the original Markdown."`
	Revision    string `json:"revision,omitempty" jsonschema:"Require this revision when quoting a saved note."`
	Path        string `json:"path,omitempty" jsonschema:"Existing Mu note path or share link. Omit when previewing markdown."`
	Markdown    string `json:"markdown,omitempty" jsonschema:"Unsaved Markdown to render instead of a note path."`
}

type previewResult struct {
	DisplayMode string `json:"displayMode,omitempty"`
	QuoteStart  int    `json:"quoteStart,omitempty"`
	Markdown    string `json:"markdown"`
	Path        string `json:"path,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

var errQuote = errors.New("quote missing, ambiguous or at a different position; read the current Markdown and specify an exact quote or quote_start")

// Use the same positions as Mu comments. An explicit anchor must match even
// when the quote happens to occur elsewhere exactly once.
func excerptOffset(text, quote string, start int) (int, error) {
	at := (collab.Event{Quote: quote, QuoteStart: start}).QuoteOffset(text)
	if at < 0 || start < 0 || start > 0 && collab.QuoteStart(text[:at]) != start {
		return 0, errQuote
	}
	return at, nil
}

func (n *Notebook) addPreview(s *mcp.Server, forward mcp.ToolHandler) {
	tool := &mcp.Tool{
		Name:        "preview_note",
		Description: "Cite a passage in chat with path + exact quote, or show a Mu note or unsaved Markdown. To open the article in chat use display_mode fullscreen. For a browser or T3 side preview use mu_web_link. Readers can expand into the Mu editor. Return only the requested Markdown, up to 128 KiB. Does not save or mark comments read.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)},
	}
	if html := previewHTML(); html != "" {
		tool.Meta = mcp.Meta{"ui": map[string]string{"resourceUri": previewURI}}
		s.AddResource(&mcp.Resource{URI: previewURI, Name: "Mu · Markdown preview", MIMEType: previewMIME},
			func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: previewURI, MIMEType: previewMIME, Text: html}}}, nil
			})
	}
	n.addAppTools(s, forward)
	n.addProposal(s, forward, tool.Meta)
	n.addSpaces(s, forward, tool.Meta)
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in previewInput) (*mcp.CallToolResult, previewResult, error) {
		var out previewResult
		if (in.Path == "") == (in.Markdown == "") {
			return nil, out, errors.New("provide exactly one of path or markdown")
		}
		if in.Quote == "" && in.QuoteStart != 0 || in.Path == "" && (in.Quote != "" || in.Revision != "") {
			return nil, out, errors.New("quote and revision require a saved note; quote_start requires quote")
		}
		if in.Path != "" {
			if err := store.ValidateNotePath(in.Path); err != nil {
				return nil, out, err
			}
			note, err := n.exportNote(ctx, forward, in.Path)
			if err != nil {
				return nil, out, err
			}
			if in.Revision != "" && in.Revision != note.Revision {
				return nil, out, errStale
			}
			out = previewResult{Path: in.Path, Markdown: note.Content, Revision: note.Revision}
			if in.Quote != "" {
				at, err := excerptOffset(note.Content, in.Quote, in.QuoteStart)
				if err != nil {
					return nil, previewResult{}, err
				}
				out.Markdown = in.Quote
				out.QuoteStart = collab.QuoteStart(note.Content[:at])
			}
		} else {
			out.Markdown = in.Markdown
		}
		switch in.DisplayMode {
		case "", "inline", "fullscreen", "pip":
			out.DisplayMode = in.DisplayMode
		default:
			return nil, previewResult{}, errors.New("expected inline, fullscreen or pip")
		}
		if len(out.Markdown) > previewLimit {
			return nil, previewResult{}, errors.New("preview up to 128 KiB of Markdown at a time")
		}
		// Never interpolate user data into the executable UI resource.
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: out.Markdown}}}, out, nil
	})
}
