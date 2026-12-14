package backend

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/iamludamn/mu/internal/render"
	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type exportInput struct {
	Path   string `json:"path,omitempty" jsonschema:"Note path or connected Mu link. Supply exactly one of path or html."`
	HTML   string `json:"html,omitempty" jsonschema:"Unsaved static Mu HTML fragment without fences (up to 64 KiB)."`
	Width  *int   `json:"width,omitempty" jsonschema:"Preview width in CSS pixels (320-1200, default 696). Use 330 for narrow layout."`
	Height *int   `json:"height,omitempty" jsonschema:"Inline HTML frame height in CSS pixels (64-800, default 200). Notes use their fence settings."`
	Block  *int   `json:"block,omitempty" jsonschema:"One-based top-level mu-html block in the note (default 1)."`
	Format string `json:"format,omitempty" jsonschema:"png (default) or markdown for the note with relative image links and up to 8 PNGs in order."`
}

func (in exportInput) validate() (render.Input, error) {
	v := render.Input{Width: 696, Height: 200, Block: 1, HTML: in.HTML, DocumentMode: in.Format == "markdown"}
	if (in.Path == "") == (in.HTML == "") {
		return v, errors.New("provide exactly one of path or html")
	}
	if in.Format != "" && in.Format != "png" && !v.DocumentMode {
		return v, errors.New("format must be png or markdown")
	}
	if in.Path != "" {
		if err := store.ValidateNotePath(in.Path); err != nil {
			return v, err
		}
		if in.Height != nil {
			return v, errors.New("height applies only to inline html")
		}
	} else if len(in.HTML) > 65536 || strings.TrimSpace(in.HTML) == "" || v.DocumentMode {
		return v, errors.New("provide 1–65536 bytes of static HTML for PNG preview")
	}
	if in.Width != nil {
		v.Width = *in.Width
	}
	if in.Height != nil {
		v.Height = *in.Height
	}
	if v.Width < 320 || v.Width > 1200 || v.Height < 64 || v.Height > 800 {
		return v, errors.New("width must be 320–1200 and height 64–800 CSS pixels")
	}
	if in.Block != nil {
		if *in.Block < 1 || in.Path == "" || v.DocumentMode {
			return v, errors.New("block must be a positive index for a single note PNG")
		}
		v.Block = *in.Block
	}
	return v, nil
}

// A bridge renders locally even against older servers. Never send inline HTML,
// browser options or arbitrary tool arguments to the remote notebook.
func (n *Notebook) exportNote(ctx context.Context, forward mcp.ToolHandler, path string) (Note, error) {
	if forward == nil {
		return n.read(path)
	}
	args, _ := json.Marshal(pathInput{Path: path})
	result, err := forward(ctx, &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: "read_note", Arguments: args}})
	if err != nil {
		return Note{}, err
	}
	var note Note
	raw, err := json.Marshal(result.StructuredContent)
	if result.IsError || err != nil || json.Unmarshal(raw, &note) != nil || note.Revision == "" {
		return Note{}, errors.New("cannot read note. Check its path and read access")
	}
	return note, nil
}

func (n *Notebook) addExport(s *mcp.Server, forward mcp.ToolHandler) {
	mcp.AddTool(s, &mcp.Tool{Name: "export_mu_html", Description: "Preview static html without saving or export a note's mu-html block as PNG. Returns frame and content CSS dimensions, overflowX/Y and actual 2x PNG sizes. Use format markdown for a note plus images. Requires Chromium on the rendering host.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}}, func(ctx context.Context, _ *mcp.CallToolRequest, in exportInput) (*mcp.CallToolResult, any, error) {
		input, err := in.validate()
		if err != nil {
			return nil, nil, err
		}
		browser, err := render.Browser(forward != nil)
		if err != nil {
			return nil, nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if in.Path != "" {
			note, err := n.exportNote(ctx, forward, in.Path)
			if err != nil {
				return nil, nil, err
			}
			if len(note.Content) > 1<<20 {
				return nil, nil, errors.New("export notes up to 1 MiB or preview an individual HTML fragment")
			}
			input.Markdown = note.Content
		}
		out, err := render.Run(ctx, browser, input)
		if err != nil {
			return nil, nil, err
		}
		result := &mcp.CallToolResult{}
		if input.DocumentMode {
			result.Content = append(result.Content, &mcp.TextContent{Text: out.Markdown})
		}
		for _, image := range out.Images {
			data := image.Data
			image.Data = nil
			meta, _ := json.Marshal(image)
			result.Content = append(result.Content, &mcp.TextContent{Text: string(meta)}, &mcp.ImageContent{MIMEType: "image/png", Data: data})
		}
		return result, nil, nil
	})
}
