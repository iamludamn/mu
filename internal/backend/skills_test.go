package backend

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func skillClient(t *testing.T) *mcp.Client {
	t.Helper()
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{Extensions: map[string]any{skillsExtension: struct{}{}}}})
	if err := mcp.AddSendingCustomMethod[*mcp.ListResourcesParams, *skillResult](c, "skills/list"); err != nil {
		t.Fatal(err)
	}
	if err := mcp.AddSendingCustomMethod[*mcp.ReadResourceParams, *skillResult](c, "skills/get"); err != nil {
		t.Fatal(err)
	}
	return c
}

// Exercise the same surface over authenticated HTTP and an offline bridge.
func checkHTMLSkill(t *testing.T, s *mcp.ClientSession, tools []*mcp.Tool) {
	t.Helper()
	ctx := t.Context()
	discover, err := s.Discover(ctx, nil)
	if err != nil || discover.Capabilities.Resources == nil || discover.Capabilities.Extensions[skillsExtension] == nil {
		t.Fatalf("discover: %+v %v", discover, err)
	}
	hinted, readOnly := false, false
	for _, tool := range tools {
		if tool.Name == "write_note" {
			hinted = strings.Contains(tool.Description, "read_mu_html_guide")
		}
		if tool.Name == "read_mu_html_guide" {
			readOnly = tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		}
	}
	if !hinted || !readOnly || strings.Contains(discover.Instructions, "# Mu HTML components") {
		t.Fatal("expected compact discovery with a read-only fallback")
	}
	list, err := mcp.CallCustomMethod[*mcp.ListResourcesParams, *skillResult](ctx, s, "skills/list", &mcp.ListResourcesParams{})
	if err != nil || list.ResultType != "complete" || list.CacheScope == "" || len(list.Skills) != 1 || list.Skills[0].URI != skillURI {
		t.Fatalf("list: %+v %v", list, err)
	}
	get := func(uri string) (*skillResult, error) {
		return mcp.CallCustomMethod[*mcp.ReadResourceParams, *skillResult](ctx, s, "skills/get", &mcp.ReadResourceParams{URI: uri})
	}
	got, err := get(skillURI)
	if err != nil || got.ResultType != "complete" || got.CacheScope == "" || !reflect.DeepEqual(got.Skill, &list.Skills[0]) {
		t.Fatalf("get: %+v %v", got, err)
	}
	resources, err := s.ListResources(ctx, nil)
	if err != nil || len(got.Skill.Resources) != 5 {
		t.Fatalf("resources: %+v %v", resources, err)
	}
	remaining := map[string]bool{}
	for _, r := range resources.Resources {
		if strings.HasPrefix(r.URI, skillRoot) {
			remaining[r.URI] = true
		}
		if r.URI == skillURI && (r.Name != "mu-html" || r.MIMEType != "text/markdown" || r.Description == "" || r.Description != got.Skill.Frontmatter["description"]) {
			t.Fatalf("entry point metadata: %+v", r)
		}
	}
	guide := func(file string) *mcp.CallToolResult {
		t.Helper()
		r, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "read_mu_html_guide", Arguments: guideInput{File: file}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, ref := range got.Skill.Resources {
		if !remaining[ref.URI] || !strings.HasPrefix(ref.URI, skillRoot) {
			t.Fatal(ref.URI)
		}
		delete(remaining, ref.URI)
		name := strings.TrimPrefix(ref.URI, skillRoot)
		want, err := os.ReadFile("../../skills/mu-html/" + name)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.ReadResource(ctx, &mcp.ReadResourceParams{URI: ref.URI})
		if err != nil || len(r.Contents) != 1 || r.Contents[0].URI != ref.URI || r.Contents[0].Text != string(want) || ref.Size != len(want) || ref.Digest != fmt.Sprintf("sha256:%x", sha256.Sum256(want)) {
			t.Fatalf("invalid resource %s: %v", name, err)
		}
		if name == "SKILL.md" {
			name = ""
		}
		if tool := guide(name); tool.IsError || len(tool.Content) != 1 || tool.Content[0].(*mcp.TextContent).Text != string(want) {
			t.Fatalf("guide mismatch for %q", name)
		}
	}
	if len(remaining) != 0 {
		t.Fatal("unexpected skill resources", remaining)
	}
	for _, file := range []string{"../go.mod", "%2e%2e/go.mod", "/etc/passwd", "references/../SKILL.md", "SKILL.md?x", "file:///tmp/x"} {
		var rpcErr *jsonrpc.Error
		if _, err := get(skillRoot + file); !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeInvalidParams {
			t.Fatalf("invalid skill %s: %v", file, err)
		}
		if _, err := s.ReadResource(ctx, &mcp.ReadResourceParams{URI: skillRoot + file}); err == nil || !guide(file).IsError {
			t.Fatalf("unexpected file access: %s", file)
		}
	}
}
