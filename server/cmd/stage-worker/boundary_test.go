package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Check the transitive production graph. Tests may still use a real Stage
// server to exercise a worker, and vice versa.
func TestProductBoundaries(t *testing.T) {
	const internal = "github.com/flexdinesh/stage/server/internal/"
	for _, tc := range []struct {
		command  string
		required []string
		excluded []string
	}{
		{"stage", []string{"serve", "webui", "db/sqlite", "workerchan"}, []string{"worker", "workercli", "workersetup"}},
		{"stage-worker", []string{"worker", "workercli", "workersetup", "agenttools", "sampling"}, []string{"api", "auth", "coordinator", "database/sql", "db", "discovery", "engine", "machine/storeports", "notify", "observe", "ownercontrol", "release", "schedule", "serve", "updates", "webui", "workevent"}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "../"+tc.command)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list: %v\n%s", err, out)
			}
			deps := map[string]bool{}
			for dep := range strings.FieldsSeq(string(out)) {
				pkg := strings.TrimPrefix(dep, internal)
				deps[pkg] = true
				if tc.command == "stage-worker" {
					for _, prefix := range []string{"db/", "modernc.org/sqlite", "github.com/jackc/pgx", "github.com/pressly/goose"} {
						if strings.HasPrefix(pkg, prefix) {
							t.Errorf("worker links storage package %s", dep)
						}
					}
				}
			}
			for _, pkg := range tc.required {
				if !deps[pkg] {
					t.Errorf("missing %s", pkg)
				}
			}
			for _, pkg := range tc.excluded {
				if deps[pkg] {
					t.Errorf("unexpected dependency on %s", pkg)
				}
			}
		})
	}
}
