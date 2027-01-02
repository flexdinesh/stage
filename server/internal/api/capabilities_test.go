package api_test

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/capabilities"
	"github.com/flexdinesh/stage/server/internal/cli"
)

// Every declared operation is the same on all its surfaces (ADR 0049): the
// MCP tool NAME_VERB, `stage NAME VERB`, an agent route and a row in
// docs/reference/NAME.md. A tool's old names still find it.
func TestDeclaredOperations(t *testing.T) {
	var routes map[string]string
	newEnv(t, func(d *api.Deps) { routes = api.RouteTeams(*d) })
	run := func(args ...string) (int, string) {
		var out, stderr bytes.Buffer
		code := cli.Run(t.Context(), args, cli.Env{
			Stdin: strings.NewReader(""), Stdout: &out, Stderr: &stderr, Home: t.TempDir(),
			Getenv: func(string) string { return "" },
		})
		return code, out.String() + stderr.String()
	}
	for _, c := range capabilities.All() {
		page, err := os.ReadFile("../../../docs/reference/" + c.Name + ".md")
		if err != nil {
			t.Error(err)
		}
		if len(c.Operations) == 0 {
			t.Errorf("%s declares no operation", c.Name)
		}
		for _, op := range c.Operations {
			tool := c.Tool(op)
			for _, name := range append([]string{tool}, op.Formerly...) {
				if code, out := run("tools", name); code != 0 || !strings.HasPrefix(out, tool) {
					t.Errorf("stage tools %s is not %s: %d %.80s", name, tool, code, out)
				}
			}
			if code, out := run(append(append([]string{c.Name}, strings.Fields(op.Verb)...), "--help")...); code != 0 || out != c.Help {
				t.Errorf("stage %s %s --help: %d %.80s", c.Name, op.Verb, code, out)
			}
			if !strings.HasPrefix(routes[op.Route], "agent/") {
				t.Errorf("%s: %q is %q, want an agent route", tool, op.Route, routes[op.Route])
			}
			route := strings.NewReplacer("{", ":", "}", "").Replace(op.Route)
			if !slices.ContainsFunc(strings.Split(string(page), "\n"), func(line string) bool {
				return strings.HasPrefix(line, "| `stage "+c.Name+" "+op.Verb) && strings.Contains(line, "| `"+tool+"` | `"+route+"` |")
			}) {
				t.Errorf("docs/reference/%s.md has no operations row for %s (%s)", c.Name, tool, route)
			}
		}
	}
}
