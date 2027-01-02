package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An installed CLI can be older than the server it reaches (ADR 0028): a
// command, flag or tool the agent was told about is missing here. The CLI
// compares its own tools with the server's HTTP MCP tools to say so, and
// `stage call` runs a tool it lacks on the server.

// newerServerTimeout bounds the check on an error path.
const newerServerTimeout = 3 * time.Second

// serverToolSession connects to the server's own HTTP MCP endpoint (full
// profile) the way the CLI reaches its API, naming the CLI's caller.
// named: send the caller (a tool call; listing needs none).
func serverToolSession(ctx context.Context, ops *agenttools.Ops, named bool) (*mcp.ClientSession, error) {
	header := http.Header{}
	if named {
		if s, err := ops.CallerSession(ctx); err == nil && s != nil {
			header.Set(agentctx.CallerHeader, fmt.Sprintf("%d:%s", s.ConnectionID, s.ExternalSessionID))
		}
	}
	t := &mcp.StreamableClientTransport{
		Endpoint: ops.Client.MCPEndpoint(), HTTPClient: ops.Client.MCPHTTPClient(header),
		MaxRetries: -1, DisableStandaloneSSE: true,
	}
	return mcp.NewClient(&mcp.Implementation{Name: "stage-cli", Version: agenttools.Version}, nil).Connect(ctx, t, nil)
}

// serverTool connects to the server's MCP endpoint when it lists name and
// this CLI (local) does not, returning the session and the gap.
func serverTool(ctx context.Context, ops *agenttools.Ops, local []*mcp.Tool, name string) (*mcp.ClientSession, toolGap, bool) {
	ss, err := serverToolSession(ctx, ops, true)
	if err != nil {
		return nil, toolGap{}, false
	}
	server, err := listTools(ctx, ss)
	if err != nil || !slices.ContainsFunc(server, func(t *mcp.Tool) bool { return t.Name == name }) {
		_ = ss.Close()
		return nil, toolGap{}, false
	}
	return ss, gapOf(local, server), true
}

// toolGap is what the server's tools have that this CLI's lack.
type toolGap struct {
	tools  []string // tool names
	fields []string // tool.field input properties of tools both have
}

func (g toolGap) empty() bool { return len(g.tools) == 0 && len(g.fields) == 0 }

// gapOf compares this CLI's tools (local) with the server's. A tool an older
// server lists under its former name is not a gap.
func gapOf(local, server []*mcp.Tool) toolGap {
	var g toolGap
	for _, st := range server {
		name := agenttools.CurrentTool(st.Name)
		i := slices.IndexFunc(local, func(t *mcp.Tool) bool { return t.Name == name })
		if i < 0 {
			g.tools = append(g.tools, st.Name)
			continue
		}
		if name != st.Name {
			continue // its arguments are older too
		}
		have := inputFields(local[i])
		for _, f := range inputFields(st) {
			if !slices.Contains(have, f) {
				g.fields = append(g.fields, st.Name+"."+f)
			}
		}
	}
	slices.Sort(g.tools)
	slices.Sort(g.fields)
	return g
}

// inputFields are a tool's input schema property names.
func inputFields(t *mcp.Tool) []string {
	b, err := json.Marshal(t.InputSchema)
	if err != nil {
		return nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	var out []string
	for k := range s.Properties {
		out = append(out, k)
	}
	return out
}

// newerServerGap lists both tool sets and compares them. Any failure
// (unreachable, older server without /mcp) is no gap: the check is advice.
func newerServerGap(ctx context.Context, ops *agenttools.Ops) (toolGap, client.Health) {
	ctx, cancel := context.WithTimeout(ctx, newerServerTimeout)
	defer cancel()
	cs, err := toolSession(ctx, ops)
	if err != nil {
		return toolGap{}, client.Health{}
	}
	defer cs.Close()
	local, err := listTools(ctx, cs)
	if err != nil {
		return toolGap{}, client.Health{}
	}
	ss, err := serverToolSession(ctx, ops, false)
	if err != nil {
		return toolGap{}, client.Health{}
	}
	defer ss.Close()
	server, err := listTools(ctx, ss)
	if err != nil {
		return toolGap{}, client.Health{}
	}
	h, _ := ops.Client.Health(ctx)
	return gapOf(local, server), h
}

// warnNewerServer prints what the server has that this CLI lacks, if
// anything: the command that just failed may be one of them.
func warnNewerServer(w io.Writer, cli string, url string, g toolGap, h client.Health) {
	server := "the Stage server"
	if url != "" {
		server += " at " + url
	}
	if h.Version != "" {
		server += " (" + h.Version + ")"
	}
	var lacks []string
	if len(g.tools) > 0 {
		lacks = append(lacks, "tools "+listSome(g.tools))
	}
	if len(g.fields) > 0 {
		lacks = append(lacks, "inputs "+listSome(g.fields))
	}
	Warn(w, "This %s CLI (%s) is older than %s: the server has %s that this CLI lacks, so a newer command or flag may be missing here.",
		cli, buildinfo.Version, server, strings.Join(lacks, " and "))
	fmt.Fprintf(w, "Ask the user to update the CLI (%s). Meanwhile, %s call TOOL JSON runs a tool this CLI lacks on the server, or use the HTTP API (/api).\n", updateHint(cli), cli)
}

// updateHint is how this installation updates.
func updateHint(cli string) string {
	if buildinfo.Identity == "stage-dev" {
		return "rerun scripts/install-dev.sh from a Stage checkout, or " + cli + " worker update on a worker machine"
	}
	return cli + " update"
}

// listSome names up to five items.
func listSome(items []string) string {
	if len(items) <= 5 {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:5], ", "), len(items)-5)
}

// serverCommands are the commands that reach the server's agent API: a
// usage error there may be a command, flag or tool this CLI lacks.
var serverCommands = []string{
	"context", "show", "projects", "models", "workspaces", "workspace", "action", "task", "tasks",
	"schedule", "schedules", "tree", "trees", "next", "sudo", "tools", "call", "mcp",
}

// localCommands never reach the agent API.
var localCommands = []string{
	"help", "-h", "--help", "guide", "status", "auth", "harness", "machine", "machines", "worker",
	"version", "service", "install", "update", "uninstall", "setup", "serve", "db",
}

// checksNewerServer reports whether a usage error from args warrants the
// check: an agent command, or a command this CLI does not know.
func checksNewerServer(args []string) bool {
	if len(args) == 0 {
		return false
	}
	return slices.Contains(serverCommands, args[0]) || !slices.Contains(localCommands, args[0])
}

// urlFlag is the --url a command line passes, else "".
func urlFlag(args []string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--url="); ok {
			return v
		}
		if v, ok := strings.CutPrefix(a, "-url="); ok {
			return v
		}
		if (a == "--url" || a == "-url") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
