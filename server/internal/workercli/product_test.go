package workercli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/notices"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/workercli"
)

func TestProductCommands(t *testing.T) {
	for _, tc := range []struct {
		product         string
		run             func(context.Context, []string, cli.Env) int
		present, absent []string
	}{
		{"worker", workercli.Run, []string{"worker join", "worker service", "worker harness"}, []string{"serve", "db", "owner", "service", "machine pair", "machine key", "machine rename", "machine rm", "machine update", "machine policy", "harness KIND"}},
		{"stage", cli.Run, []string{"serve", "service", "machine", "harness"}, []string{"worker"}},
	} {
		t.Run(tc.product, func(t *testing.T) {
			var out, stderr bytes.Buffer
			env := cli.Env{Home: t.TempDir(), Stdout: &out, Stderr: &stderr, Getenv: func(string) string { return "" }, Schema: 17}
			run := func(want int, args ...string) string {
				t.Helper()
				out.Reset()
				stderr.Reset()
				if code := tc.run(t.Context(), args, env); code != want {
					t.Fatalf("%v exited %d, want %d: %s %s", args, code, want, &out, &stderr)
				}
				return out.String()
			}
			help := run(0, "help")
			for _, cmd := range append(tc.present, "task", "setup", "mcp", "install", "version", "licenses", "update", "uninstall") {
				if !strings.Contains(help, "\n  stage "+cmd+" ") {
					t.Errorf("%s missing from help", cmd)
				}
			}
			for _, cmd := range tc.absent {
				if strings.Contains(help, "\n  stage "+cmd+" ") {
					t.Errorf("%s advertised in help", cmd)
				}
				run(2, strings.Fields(cmd)...)
				if tc.product == "worker" && !strings.Contains(stderr.String(), "requires a full Stage installation") {
					t.Errorf("%s: %s", cmd, &stderr)
				}
			}
			if got := run(0, "licenses"); got != notices.Text || got == "" {
				t.Error("licenses must print the third-party notices")
			}
			var b service.BuildInfo
			if err := json.Unmarshal([]byte(run(0, "version", "--json")), &b); err != nil || b.Product != tc.product {
				t.Fatalf("version %v: %+v", err, b)
			}
			if tc.product == "worker" {
				if b.Schema != 0 || len(b.Engines) > 0 || !strings.HasSuffix(b.ServiceUnit, "-worker.service") {
					t.Fatalf("worker metadata: %+v", b)
				}
				if got := run(0); got != help {
					t.Error("bare worker must show help")
				}
				run(2, "install", "--headless", "--from", t.TempDir())
				run(2, "install", "--worker=false", "--from", t.TempDir())
				run(2, "install", "--desktop", "--from", t.TempDir())
				run(install.CodeVerify, "install", "--worker", "--from", t.TempDir())
			} else {
				run(2, "install", "--worker", "--from", t.TempDir())
			}
		})
	}
}
