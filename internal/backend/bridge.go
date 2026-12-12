package backend

import (
	"context"
	"sync"

	"github.com/iamludamn/mu/internal/cloud"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RunBridge terminates the local agent handshake without waiting for the VPN.
// Only actual tool calls use the self-hosted server. Never replay a failed write.
func RunBridge(ctx context.Context, profile *cloud.Client, local mcp.Transport) error {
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
	forward := func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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
	return (&Notebook{}).toolServer(forward, profile.Endpoint).Run(ctx, local)
}
