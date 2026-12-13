package backend

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/iamludamn/mu/skills"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gopkg.in/yaml.v3"
)

const (
	skillsExtension = "io.modelcontextprotocol/skills"
	skillRoot       = "skill://mu-html/"
	skillURI        = skillRoot + "SKILL.md"
	skillHint       = "For Mu HTML components, reports, timelines or UML, use the mu-html skill or call read_mu_html_guide before writing. Skip for ordinary Markdown."
)

// SEP-2640 Beta. The manifest is small and always complete, so no directory
// listing, resource templates or runtime access to a checkout are needed.
type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}
type skillEntry struct {
	URI         string         `json:"uri"`
	Frontmatter map[string]any `json:"frontmatter"`
	Resources   []skillFile    `json:"resources"`
}
type skillResult struct {
	mcp.ResultBase
	mcp.Cacheable
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills,omitempty"`
	Skill      *skillEntry  `json:"skill,omitempty"`
}

func htmlBundle() (skillEntry, map[string]string) {
	entry := skillEntry{URI: skillURI}
	files := make(map[string]string)
	err := fs.WalkDir(skills.Files, "mu-html", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := skills.Files.ReadFile(name)
		if err != nil {
			return err
		}
		file := strings.TrimPrefix(name, "mu-html/")
		files[file] = string(data)
		entry.Resources = append(entry.Resources, skillFile{URI: skillRoot + file, Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data)), Size: len(data)})
		return nil
	})
	if err != nil {
		panic(err)
	}
	header, _, ok := strings.Cut(files["SKILL.md"], "\n---\n")
	if !ok || yaml.Unmarshal([]byte(header), &entry.Frontmatter) != nil || entry.Frontmatter["name"] != "mu-html" || entry.Frontmatter["description"] == nil {
		panic("invalid embedded mu-html frontmatter")
	}
	return entry, files
}

type guideInput struct {
	File string `json:"file,omitempty" jsonschema:"Default SKILL.md. For layouts use references/blocks.md. For UML examples use references/mail-delivery.md."`
}

// Register locally even on the stdio bridge. Discovery and guide reads must
// work offline without forwarding any notebook requests.
func addHTMLSkill(s *mcp.Server) {
	entry, files := htmlBundle()
	for file, text := range files {
		mime := map[string]string{".md": "text/markdown", ".yaml": "application/yaml", ".cjs": "text/javascript"}[path.Ext(file)]
		resource := &mcp.Resource{URI: skillRoot + file, Name: file, MIMEType: mime}
		if file == "SKILL.md" {
			resource.Name = entry.Frontmatter["name"].(string)
			resource.Description = entry.Frontmatter["description"].(string)
		}
		s.AddResource(resource, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{Text: text}}}, nil
		})
	}
	result := skillResult{ResultType: "complete", Cacheable: mcp.Cacheable{TTLMs: 300000, CacheScope: "public"}}
	if err := mcp.AddReceivingCustomMethod(s, "skills/list", func(_ context.Context, _ *mcp.ServerSession, p *mcp.ListResourcesParams) (*skillResult, error) {
		if p != nil && p.Cursor != "" {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Invalid skills cursor"}
		}
		out := result
		out.Skills = []skillEntry{entry}
		return &out, nil
	}); err != nil {
		panic(err)
	}
	if err := mcp.AddReceivingCustomMethod(s, "skills/get", func(_ context.Context, _ *mcp.ServerSession, p *mcp.ReadResourceParams) (*skillResult, error) {
		if p == nil || p.URI != skillURI {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Unknown skill URI"}
		}
		out := result
		out.Skill = &entry
		return &out, nil
	}); err != nil {
		panic(err)
	}

	mcp.AddTool(s, &mcp.Tool{Name: "read_mu_html_guide", Description: "Read one built-in mu-html guide file for static Mu reports, comparisons, timelines, diagrams and UML. Start with no arguments, then request only the relevant reference. Does not access notes or execute files.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}}, func(_ context.Context, _ *mcp.CallToolRequest, in guideInput) (*mcp.CallToolResult, any, error) {
		if in.File == "" {
			in.File = "SKILL.md"
		}
		text, ok := files[in.File]
		if !ok {
			return nil, nil, errors.New("unknown mu-html file. Use SKILL.md, references/blocks.md or references/mail-delivery.md")
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
}
