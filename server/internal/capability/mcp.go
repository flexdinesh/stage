package capability

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Schemas are input schemas by field type.
type Schemas map[reflect.Type]*jsonschema.Schema

// InputSchema is In's tool input schema. types adds schemas for field types
// of its own; PATCH fields already tell an omitted value from a null.
func InputSchema[In any](types ...Schemas) *jsonschema.Schema {
	all := Schemas{
		reflect.TypeFor[contract.Optional[string]](): {Types: []string{"string", "null"}},
		reflect.TypeFor[contract.Optional[int64]]():  {Types: []string{"integer", "null"}},
	}
	for _, t := range types {
		maps.Copy(all, t)
	}
	input, err := jsonschema.For[In](&jsonschema.ForOptions{TypeSchemas: all})
	if err != nil {
		panic(fmt.Sprintf("MCP input schema of %v: %v", reflect.TypeFor[In](), err))
	}
	return input
}

// AddTool registers op as tool. op's context names the caller the request
// claims. Results use the REST shapes as JSON.
func AddTool[In, Out any](s *mcp.Server, api *API, tool *mcp.Tool, op func(context.Context, In) (Out, error)) {
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		claim, err := api.metaClaim(ctx, req.Params.GetMeta())
		if err != nil {
			return nil, nil, err
		}
		if header, _ := ctx.Value(headerKey{}).(*contract.SessionRef); header != nil {
			if claim != nil && *claim != *header {
				return nil, nil, fmt.Errorf("the %s header conflicts with the request's session metadata", agentctx.CallerHeader)
			}
			claim = header
		}
		if claim != nil {
			ctx = context.WithValue(ctx, claimKey{}, claim)
		}
		out, err := op(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return nil, out, nil
	})
}

// WithHeaderCaller is ctx for an HTTP MCP request whose
// Stage-Caller-Session header names ref.
func WithHeaderCaller(ctx context.Context, ref contract.SessionRef) context.Context {
	return context.WithValue(ctx, headerKey{}, &ref)
}

// metaClaim is the caller a harness names in MCP request _meta: a key its
// descriptor declares (harness.Attribution.MetaKeys), resolved to that
// kind's active configured connection on the caller's machine.
func (api *API) metaClaim(ctx context.Context, meta map[string]any) (*contract.SessionRef, error) {
	candidate := false
	for k := range meta {
		candidate = candidate || harnessMetaKey(k)
	}
	if !candidate {
		return nil, nil
	}
	hs, err := api.Client.Harnesses(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range hs.Harnesses {
		for _, key := range d.Attribution.MetaKeys {
			value, present := meta[key]
			if !present {
				continue
			}
			id, ok := value.(string)
			if !ok || strings.TrimSpace(id) == "" {
				return nil, fmt.Errorf("%s request metadata %s must be a nonempty session ID", d.Name, key)
			}
			c, err := api.Client.ResolveConnection(ctx, d.Kind, "")
			if client.IsStatus(err, http.StatusNotFound) {
				return nil, fmt.Errorf("configure the %s connection in Stage before using %s session metadata", d.Name, d.Name)
			}
			if err != nil {
				return nil, err
			}
			return &contract.SessionRef{ConnectionID: c.ID, ExternalSessionID: id}, nil
		}
	}
	return nil, nil
}

// harnessMetaKey reports whether a _meta key may be a harness's: not
// progressToken and not under a prefix MCP reserves (second label
// modelcontextprotocol or mcp, e.g. io.modelcontextprotocol/clientInfo).
func harnessMetaKey(key string) bool {
	prefix, _, ok := strings.Cut(key, "/")
	if !ok {
		return key != "progressToken"
	}
	labels := strings.Split(prefix, ".")
	return len(labels) < 2 || (labels[1] != "modelcontextprotocol" && labels[1] != "mcp")
}

// headerKey holds the Stage-Caller-Session header of an HTTP MCP request.
type headerKey struct{}
