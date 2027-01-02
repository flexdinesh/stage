package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/instructions"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// homeFiles is every file, folder and link below dir, by path.
func homeFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		out[path] = info.Mode().String()
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			to, err := os.Readlink(path)
			out[path] += " " + to
			return err
		case info.Mode().IsRegular():
			b, err := os.ReadFile(path)
			out[path] += " " + string(b)
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSharedInstructions: the owner's text reaches the main server's machine
// and a worker, a worker that was away catches up, and turning it off or
// removing the machine leaves both home directories as they were.
func TestSharedInstructions(t *testing.T) {
	short := isolate(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	serverHome, home := filepath.Join(short, "h"), t.TempDir()
	write(filepath.Join(serverHome, ".claude/CLAUDE.md"), "the server's own\n")
	write(filepath.Join(home, "dotfiles/claude.md"), "my own\n")
	write(filepath.Join(home, ".codex/config.toml"), "")
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	claude, codex := filepath.Join(home, ".claude/CLAUDE.md"), filepath.Join(home, ".codex/AGENTS.md")
	if err := os.Symlink("../dotfiles/claude.md", claude); err != nil {
		t.Fatal(err)
	}
	serverBefore, before := homeFiles(t, serverHome), homeFiles(t, home)
	holds := func(path, text string) {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || string(b) != text {
			t.Fatalf("%s: %q %v", path, b, err)
		}
	}
	same := func(what, dir string, want map[string]string) {
		t.Helper()
		if got := homeFiles(t, dir); !maps.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", what, got, want)
		}
	}

	m := newMain(t, short)
	p, err := m.client().PairMachine(t.Context(), "box")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "w", worker.DirName, worker.ConfigFile)
	c, err := worker.Join(t.Context(), worker.JoinOptions{Link: p.Link, ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	var done chan error
	stop := func() {}
	run := func(files *agentfiles.Manager) {
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan error, 1)
		done, stop = ended, cancel
		go func() {
			ended <- worker.Run(ctx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, AgentFiles: files})
		}()
	}
	t.Cleanup(func() { stop() })
	files := func() *agentfiles.Manager { return agentfiles.New(home, worker.Dir(cfgPath), nil, nil) }

	type reply struct {
		instructions.Machine
		Code     string
		Revision int64
		Machines []instructions.Machine
		Files    json.RawMessage `json:"files"`
	}
	call := func(method, path, body string, want int, headers ...string) reply {
		t.Helper()
		req, err := http.NewRequest(method, m.url+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out reply
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != want || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %+v %v, want %d", method, path, res.StatusCode, out, err, want)
		}
		return out
	}
	status := func(r reply, agent string) string {
		t.Helper()
		var fs []agentfiles.File
		if err := json.Unmarshal(r.Files, &fs); err != nil {
			t.Fatal(err)
		}
		for _, f := range fs {
			if f.Agent == agent {
				return f.Status
			}
		}
		return ""
	}
	box, local := fmt.Sprintf("/api/machines/%d/instructions", c.MachineID), "/api/machines/1/instructions"
	online := func(want string) {
		t.Helper()
		eventually(t, want, func() bool { return call("GET", box, "", 200).Status == want })
	}

	// No agent reads or changes any of it.
	for _, r := range [][2]string{{"GET", "/api/instructions"}, {"PUT", "/api/instructions"}, {"GET", box}, {"PATCH", box}, {"POST", box + "/use"}, {"GET", box + "/files"}} {
		for _, h := range [][2]string{{principal.ToolTransportHeader, "mcp"}, {agentctx.CallerHeader, "1:session"}} {
			if got := call(r[0], r[1], "{}", 403, h[0], h[1]); got.Code != "principal_forbidden" {
				t.Fatalf("%v as an agent: %+v", r, got)
			}
		}
	}

	run(files())
	online(instructions.StatusUpdated)
	if r := call("PUT", "/api/instructions", `{"text":"one","revision":0}`, 200); r.Revision != 1 || len(r.Machines) != 0 {
		t.Fatalf("first save: %+v", r)
	}
	same("nothing by itself", home, before)
	if r := call("POST", box+"/use", `{"agent":"claude"}`, 409); r.Code != instructions.CodeOff {
		t.Fatalf("use while off: %+v", r)
	}
	if r := call("GET", box+"/files", "", 200); !strings.Contains(string(r.Files), "my own") {
		t.Fatalf("files there now: %s", r.Files)
	}
	r := call("PATCH", box, `{"on":true,"extra":"only here"}`, 200)
	if r.Status != instructions.StatusUpdated || status(r, "claude") != agentfiles.StatusOwn || status(r, "codex") != agentfiles.StatusCurrent {
		t.Fatalf("on: %+v %s", r, r.Files)
	}
	holds(claude, "my own\n")
	holds(codex, "one\n\nonly here\n")
	if r := call("POST", box+"/use", `{"agent":"claude"}`, 200); status(r, "claude") != agentfiles.StatusCurrent {
		t.Fatalf("use: %s", r.Files)
	}
	holds(claude, "one\n\nonly here\n")
	holds(filepath.Join(home, "dotfiles/claude.md"), "my own\n")
	if r := call("POST", box+"/use", `{"agent":"opencode"}`, 409); r.Code != "agent_not_found" {
		t.Fatalf("an agent that is not there: %+v", r)
	}
	call("PATCH", local, `{"on":true}`, 200)
	call("POST", local+"/use", `{"agent":"claude"}`, 200)
	holds(filepath.Join(serverHome, ".claude/CLAUDE.md"), "one\n")

	// The worker is away while the text changes.
	stop()
	<-done
	eventually(t, "the worker to be away", func() bool { return call("GET", box, "", 200).Status == instructions.StatusOffline })
	if r := call("GET", box, "", 200); status(r, "claude") != agentfiles.StatusCurrent {
		t.Fatalf("last known files: %s", r.Files)
	}
	if r := call("PUT", "/api/instructions", `{"text":"stale","revision":0}`, 409); r.Code != "instructions_changed" {
		t.Fatalf("stale save: %+v", r)
	}
	r = call("PUT", "/api/instructions", `{"text":"two","revision":1}`, 200)
	if len(r.Machines) != 2 || r.Machines[0].Status != instructions.StatusUpdated || r.Machines[1].Status != instructions.StatusOffline {
		t.Fatalf("save: %+v", r.Machines)
	}
	holds(filepath.Join(serverHome, ".claude/CLAUDE.md"), "two\n")
	holds(claude, "one\n\nonly here\n")
	run(files())
	online(instructions.StatusUpdated)
	holds(claude, "two\n\nonly here\n")
	holds(codex, "two\n\nonly here\n")

	for _, path := range []string{box, local} {
		if r := call("PATCH", path, `{"on":false}`, 200); r.Status != instructions.StatusUpdated || string(r.Files) != "[]" {
			t.Fatalf("off: %+v %s", r, r.Files)
		}
	}
	same("off", home, before)
	same("off on the server", serverHome, serverBefore)

	// A worker from before shared instructions says so.
	stop()
	<-done
	run(nil)
	online(instructions.StatusWorkerOutdated)
	stop()
	<-done

	// Removing the machine is the same as turning it off.
	run(files())
	online(instructions.StatusUpdated)
	call("PATCH", box, `{"on":true}`, 200)
	call("POST", box+"/use", `{"agent":"claude"}`, 200)
	holds(claude, "two\n\nonly here\n")
	if err := m.client().RemoveMachine(t.Context(), c.MachineID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, worker.ErrRevoked) {
		t.Fatalf("removed worker: %v", err)
	}
	same("removed", home, before)

	// And so is leaving from a worker that does not run.
	if p, err = m.client().PairMachine(t.Context(), "box"); err != nil {
		t.Fatal(err)
	}
	if c, err = worker.Join(t.Context(), worker.JoinOptions{Link: p.Link, ConfigPath: cfgPath}); err != nil {
		t.Fatal(err)
	}
	box = fmt.Sprintf("/api/machines/%d/instructions", c.MachineID)
	run(files())
	online(instructions.StatusUpdated)
	if r := call("PATCH", box, `{"on":true}`, 200); status(r, "codex") != agentfiles.StatusCurrent {
		t.Fatalf("joined again: %s", r.Files)
	}
	stop()
	<-done
	if res, err := worker.Leave(t.Context(), worker.LeaveOptions{ConfigPath: cfgPath, AgentFiles: files()}); err != nil || len(res.Kept) != 0 {
		t.Fatalf("leave: %+v %v", res, err)
	}
	same("left", home, before)
}
