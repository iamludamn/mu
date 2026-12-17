package backend

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const browserHint = "When reporting a note to the user, include its latest browserUrl as a clickable Markdown link in the chat reply. It opens the running Mu workspace on this Mac, grants workspace access, and expires after one use, 15 minutes or restart. Never fetch it, share it externally or save it in notes or comments. If missing or expired, call get_note_link. Never invent a URL."

type browserResult struct {
	BrowserURL string `json:"browserUrl"`
}

// RunBridge terminates the local agent handshake without waiting for the VPN.
// Only actual tool calls use the self-hosted server. Never replay a failed write.
func RunBridge(ctx context.Context, profile *cloud.Client, local mcp.Transport, link func(context.Context, string) (string, error)) error {
	remote := &mcp.StreamableClientTransport{
		Endpoint: profile.Endpoint + "/mcp", HTTPClient: profile.MCPHTTPClient(),
		DisableStandaloneSSE: true, MaxRetries: -1,
	}
	var mu sync.Mutex
	var session *mcp.ClientSession
	closeSession := func() {
		if session != nil {
			session.Close()
			session = nil
		}
	}
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		closeSession()
	}()
	callRemote := func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		mu.Lock()
		defer mu.Unlock()
		if session == nil {
			client := mcp.NewClient(&mcp.Implementation{Name: "mu-stdio", Version: "1.0.0"}, nil)
			connected, err := client.Connect(ctx, remote, nil)
			if err != nil {
				return nil, err
			}
			session = connected
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: req.Params.Name, Arguments: req.Params.Arguments})
		if err != nil {
			closeSession()
		}
		return result, err
	}
	forward := func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result, err := callRemote(ctx, req)
		if err != nil || result.IsError {
			return result, err
		}
		switch req.Params.Name {
		case "read_note", "write_note", "get_timeline":
			var in pathInput
			fields, ok := result.StructuredContent.(map[string]any)
			if !ok || fields == nil || json.Unmarshal(req.Params.Arguments, &in) != nil {
				return result, nil
			}
			// A missing desktop must never turn a successful remote write into a retry.
			delete(fields, "browserUrl")
			if address, e := link(ctx, in.Path); e == nil {
				fields["browserUrl"] = address
			}
			if data, e := json.Marshal(fields); e == nil {
				result.Content = []mcp.Content{&mcp.TextContent{Text: string(data)}}
			}
		}
		return result, nil
	}
	server := (&Notebook{}).toolServer(forward, profile.Endpoint)
	mcp.AddTool(server, &mcp.Tool{Name: "get_note_link", Description: "Get a fresh local browserUrl for a synced note without reading its content. " + browserHint}, func(ctx context.Context, _ *mcp.CallToolRequest, in pathInput) (*mcp.CallToolResult, browserResult, error) {
		address, err := link(ctx, in.Path)
		return nil, browserResult{address}, err
	})
	return server.Run(ctx, local)
}
