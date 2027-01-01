package worker_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// TestWorkerSkill: a worker installs the Stage skill for its machine's agents,
// the main server shows it, and removing it from there reaches the files.
func TestWorkerSkill(t *testing.T) {
	m := newMain(t, isolate(t))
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
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	skills := &agentskill.Manager{Home: home, CLI: "stage", Record: filepath.Join(home, "skill.json")}
	done := make(chan error, 1)
	run := func(ctx context.Context, skill *agentskill.Manager) {
		done <- worker.Run(ctx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, Skill: skill})
	}
	go run(ctx, skills)

	type reply struct {
		Code  string
		Skill *agentskill.State
	}
	call := func(method, path, body string) (int, reply) {
		t.Helper()
		req, err := http.NewRequest(method, m.url+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out reply
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, out
	}
	path := fmt.Sprintf("/api/machines/%d", c.MachineID)
	status := func() string {
		if _, r := call("GET", path, ""); r.Skill != nil {
			return r.Skill.Status
		}
		return ""
	}
	eventually(t, "skill installed", func() bool { return status() == agentskill.StatusCurrent })
	file := filepath.Join(home, ".claude/skills/stage/SKILL.md")
	if b, err := os.ReadFile(file); err != nil || string(b) != agentskill.File("stage") {
		t.Fatalf("skill: %v", err)
	}

	if code, r := call("POST", path+"/skill", `{"action":"remove"}`); code != 200 || r.Skill == nil || r.Skill.Status != agentskill.StatusRemoved {
		t.Fatalf("remove: %d %+v", code, r)
	}
	if _, err := os.Stat(file); err == nil || status() != agentskill.StatusRemoved {
		t.Fatalf("still there, or not shown: %v %s", err, status())
	}
	if code, r := call("POST", path+"/skill", `{"action":"shout"}`); code != 400 {
		t.Fatalf("unknown action: %d %+v", code, r)
	}
	// This server is a test binary, which no installer put here.
	if code, r := call("POST", "/api/machines/1/skill", `{"action":"install"}`); code != 409 || r.Code != "skill_unmanaged" {
		t.Fatalf("unmanaged server: %d %+v", code, r)
	}

	// A worker from before the skill says so, instead of looking broken.
	stop()
	<-done
	ctx, stop = context.WithCancel(context.Background())
	go run(ctx, nil)
	t.Cleanup(func() { stop(); <-done })
	eventually(t, "older worker", func() bool { return status() == "worker_outdated" })
}
