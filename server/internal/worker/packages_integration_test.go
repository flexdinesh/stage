package worker_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/toolpath"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// TestMachinePackages: the main server answers for its own machine and a
// worker for its own, an agent gets neither, and a worker from before
// packages says it is too old.
func TestMachinePackages(t *testing.T) {
	short := isolate(t)
	bin := filepath.Join(short, "h", ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude", "codex", "opencode", "t3", "gh"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n[ \"$1\" = --version ] && echo 1.2.3 && exit\n[ \"$3\" = --help ]\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	m := newMain(t, short)
	ctx, stop := context.WithCancel(context.Background())
	p, err := m.client().PairMachine(ctx, "box")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "w", worker.DirName, worker.ConfigFile)
	c, err := worker.Join(ctx, worker.JoinOptions{Link: p.Link, ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	far := &packages.Machine{Packages: []packages.Package{{ID: "acme", Bin: "stage-test-acme", Install: "install acme"}}, Tools: toolpath.Process()}
	done := make(chan error, 1)
	run := func(ctx context.Context, list func(context.Context) []packages.Status) {
		done <- worker.Run(ctx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, Packages: list})
	}

	type reply struct {
		Code     string
		Packages []packages.Status
	}
	get := func(machine int64, header ...string) (int, reply) {
		t.Helper()
		req, err := http.NewRequest("GET", fmt.Sprintf("%s/api/machines/%d/packages", m.url, machine), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(header) == 2 {
			req.Header.Set(header[0], header[1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out reply
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if cc := res.Header.Get("Cache-Control"); cc != "private, no-store" {
			t.Errorf("Cache-Control %q", cc)
		}
		return res.StatusCode, out
	}

	code, local := get(1)
	if code != 200 || len(local.Packages) != 5 {
		t.Fatalf("local: %d %+v", code, local)
	}
	if s := local.Packages[1]; s.State != packages.SignedOut || s.Path != filepath.Join(bin, "codex") {
		t.Fatalf("local: %+v", s)
	}
	if code, r := get(1, agentctx.CallerHeader, "1:x"); code != 403 || r.Code != "principal_forbidden" {
		t.Fatalf("agent: %d %+v", code, r)
	}
	if code, _ := get(999); code != 404 {
		t.Fatalf("no such machine: %d", code)
	}
	if code, r := get(c.MachineID); code != 409 || r.Code != "machine_offline" {
		t.Fatalf("offline: %d %+v", code, r)
	}

	go run(ctx, far.List)
	eventually(t, "the worker's packages", func() bool {
		code, r := get(c.MachineID)
		return code == 200 && len(r.Packages) == 1 && r.Packages[0].State == packages.Missing && r.Packages[0].Steps.Install.Command == "install acme"
	})
	stop()
	<-done
	ctx, stop = context.WithCancel(context.Background())
	go run(ctx, nil)
	t.Cleanup(func() { stop(); <-done })
	eventually(t, "older worker", func() bool {
		code, r := get(c.MachineID)
		return code == 409 && r.Code == "operation_unavailable"
	})
}
