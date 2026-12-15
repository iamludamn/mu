package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/iamludamn/mu/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A local HTTP server without a configured public URL uses the request origin.
type noteOriginKey struct{}

const reviewSuffix = "&review=1"

// Resolve share URLs before dispatch, including before the stdio bridge forwards
// to older servers that only understand workspace-relative paths. Never fetch a URL.
func noteLinks(endpoint string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if call, ok := req.(*mcp.CallToolRequest); ok {
				origin := endpoint
				if origin == "" {
					origin, _ = ctx.Value(noteOriginKey{}).(string)
				}
				if err := resolveNoteLink(origin, call.Params); err != nil {
					result := &mcp.CallToolResult{}
					result.SetError(err)
					return result, nil
				}
			}
			return next(ctx, method, req)
		}
	}
}

func resolveNoteLink(endpoint string, params *mcp.CallToolParamsRaw) error {
	var input struct {
		Path     string
		Revision string
	}
	if json.Unmarshal(params.Arguments, &input) != nil {
		return nil // Schema errors are handled by the tool.
	}
	creating := (params.Name == "write_note" || params.Name == "mu_save") && input.Revision == ""
	if !strings.Contains(input.Path, "://") {
		// Enforce creation rules before either direct execution or stdio forwarding.
		if creating {
			return store.ValidateNewNotePath(input.Path)
		}
		return nil
	}
	encoded, ok := strings.CutPrefix(input.Path, strings.TrimRight(endpoint, "/")+"/app/#note=")
	encoded = strings.TrimSuffix(encoded, reviewSuffix)
	if !ok || endpoint == "" || strings.ContainsAny(encoded, "&#") {
		return errors.New("expected a Mu note link for the connected notebook")
	}
	name, err := url.QueryUnescape(encoded)
	if err != nil || store.ValidateNotePath(name) != nil {
		return errors.New("invalid Mu note link")
	}
	if creating {
		return errors.New("read the linked note first and supply its current revision")
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(params.Arguments, &args); err != nil {
		return err
	}
	args["path"], _ = json.Marshal(name)
	params.Arguments, err = json.Marshal(args)
	return err
}
