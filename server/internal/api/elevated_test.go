//go:build unix

package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/google/uuid"
)

// elevatedSudo takes the password "correct horse" like sudo does.
const elevatedSudo = `#!/bin/sh
[ "$1" = -k ] && [ $# -gt 4 ] || exit 0
prompt=$3; shift 4
stty -echo; printf '%s' "$prompt"; read -r p; stty echo; echo
[ "$p" = "correct horse" ] && exec "$@"
echo "Sorry, try again."; printf '%s' "$prompt"; read -r p
`

type elevatedFixture struct {
	*secretFixture
	env     *env
	store   *db.Store
	service *elevated.Service
	task    int64

	mu      sync.Mutex
	notices int
	told    []string
	offline bool
}

func (f *elevatedFixture) start(d api.Deps) {
	f.t.Helper()
	sudo := filepath.Join(f.t.TempDir(), "sudo")
	if err := os.WriteFile(sudo, []byte(elevatedSudo), 0o755); err != nil {
		f.t.Fatal(err)
	}
	runner := &elevate.Runner{Sudo: sudo}
	d.Elevated = &elevated.Service{Store: f.store, Log: slog.New(slog.DiscardHandler),
		Host: func(int64) (elevate.Host, bool) {
			f.mu.Lock()
			defer f.mu.Unlock()
			return runner, !f.offline
		},
		Notify: func(context.Context, int64, int, string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.notices++
		},
		Tell: func(_ context.Context, task int64, _ int, _, text string) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if task != f.task {
				return errors.New("wrong task")
			}
			f.told = append(f.told, text)
			return nil
		}}
	f.service = d.Elevated
	ctx, cancel := context.WithCancel(f.t.Context())
	if err := d.Elevated.Start(ctx); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() {
		cancel()
		d.Elevated.Wait()
		for i := 0; i < 100 && runner.Busy(); i++ {
			time.Sleep(50 * time.Millisecond)
		}
	})
	f.serve(d)
}

func (f *elevatedFixture) ask(root bool, want int, argv ...string) string {
	f.t.Helper()
	command, err := json.Marshal(argv)
	if err != nil {
		f.t.Fatal(err)
	}
	var st elevated.Status
	data := f.expect("agent", "/api/elevated", fmt.Sprintf(`{"requestId":%q,"command":%s,"root":%t,"dir":%q,"reason":"to check"}`, uuid.New(), command, root, f.t.TempDir()), want)
	if want == 200 && (json.Unmarshal([]byte(data), &st) != nil || st.State != "pending") {
		f.t.Fatalf("asked: %s", data)
	}
	return st.ID
}

func (f *elevatedFixture) view() elevated.View {
	f.t.Helper()
	var got struct{ Commands []elevated.View }
	if err := json.Unmarshal([]byte(f.expect("owner", fmt.Sprintf("/api/tasks/%d/elevated", f.task), "", 200)), &got); err != nil || len(got.Commands) == 0 {
		f.t.Fatal("no command for the owner", err)
	}
	return got.Commands[0]
}

func (f *elevatedFixture) until(what string, ok func(elevated.View) bool) elevated.View {
	f.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		v := f.view()
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("never %s: %+v", what, v)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (f *elevatedFixture) state(state string) elevated.View {
	f.t.Helper()
	return f.until(state, func(v elevated.View) bool { return v.State == state })
}

func (f *elevatedFixture) seen() (notices int, told []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.notices, append([]string(nil), f.told...)
}

func newElevatedFixture(t *testing.T) *elevatedFixture {
	var d api.Deps
	e := newEnv(t, func(deps *api.Deps) { d = *deps })
	if _, err := e.store.ConfigureAccess(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	id := e.task(e.project("/work/app").ID, "check", nil).ID
	var running task
	e.must("POST", startPath(id), nil, 200, &running)
	f := &elevatedFixture{env: e, store: e.store, task: id, secretFixture: &secretFixture{t: t, canary: "correct horse",
		caller: fmt.Sprintf("%d:%s", dbtest.T3Connection, *running.ExternalSessionID)}}
	f.start(d)
	return f
}

// The whole way of a root command: only the user's own page approves it, a
// wrong password runs nothing, and neither the password nor a hidden reply
// reaches the agent.
func TestElevatedCommand(t *testing.T) {
	f := newElevatedFixture(t)
	id := f.ask(true, 200, "sh", "-c", `stty -echo; printf 'PIN: '; read -r p; stty echo; echo; echo "pin $p"; printf 'Sure? [y/N] '; read -r a; echo "said $a"`)
	f.ask(true, 409, "id") // one at a time
	path := "/api/elevated/" + id
	allow := func(password string) string { return fmt.Sprintf(`{"allow":true,"password":%q}`, password) }
	for as, body := range map[string]string{"agent": allow("correct horse"), "untrusted": allow("correct horse")} {
		f.expect(as, path+"/decision", body, 403)
	}
	f.expect("agent", fmt.Sprintf("/api/tasks/%d/elevated", f.task), "", 403)
	f.expect("agent", fmt.Sprintf("/api/machines/%d/elevated", db.LocalMachine), `{"command":"id","root":false}`, 403)
	f.expect("stale", path, "", 404)
	f.expect("owner", path+"/decision", allow(""), 400)
	f.expect("owner", path+"/reply", `{"text":"y","hidden":false}`, 409)

	f.expect("owner", path+"/decision", allow("wrong"), 200)
	if v := f.until("rejected", func(v elevated.View) bool { return v.Rejected }); v.State != "pending" || v.Output != "" {
		t.Fatalf("after a wrong password: %+v", v)
	}
	f.expect("owner", path+"/decision", allow("correct horse"), 200)
	f.expect("owner", path+"/decision", allow("correct horse"), 409)
	if v := f.state("asking"); v.Prompt == nil || !v.Prompt.Hidden {
		t.Fatalf("PIN prompt %+v", v.Prompt)
	}
	f.expect("agent", path+"/reply", `{"text":"1","hidden":true}`, 403)
	f.expect("owner", path+"/reply", `{"text":"24681357","hidden":true}`, 200)
	f.until("confirm", func(v elevated.View) bool { return v.Prompt != nil && v.Prompt.Confirm })
	f.expect("owner", path+"/reply", `{"text":"y","hidden":false}`, 200)
	v := f.state("succeeded")
	agent := f.expect("agent", path, "", 200)
	for _, out := range []string{v.Output, agent} {
		if strings.Contains(out, "24681357") || !strings.Contains(out, "said y") {
			t.Fatalf("output %q", out)
		}
	}
	// Three waits: the approval and two questions. A wrong password is none.
	if n, _ := f.seen(); n != 3 {
		t.Errorf("%d alerts, want 3", n)
	}
	// The agent read the result itself, so its session gets no message.
	time.Sleep(4 * time.Second)
	if _, told := f.seen(); len(told) != 0 {
		t.Errorf("told %q", told)
	}
}

// A denial reaches the session of an agent that stopped waiting, once.
func TestElevatedDeniedTellsSession(t *testing.T) {
	f := newElevatedFixture(t)
	id := f.ask(false, 200, "echo", "hi")
	f.expect("owner", "/api/elevated/"+id+"/decision", `{"allow":false}`, 200)
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, told := f.seen(); len(told) == 1 && strings.Contains(told[0], "denied") && strings.Contains(told[0], "echo hi") {
			break
		} else if len(told) > 1 || time.Now().After(end) {
			t.Fatalf("told %q", told)
		}
	}
	if err := f.store.SetMachineElevated(t.Context(), db.LocalMachine, db.ElevatedOff); err != nil {
		t.Fatal(err)
	}
	f.ask(false, 409, "echo", "hi")
}

// An approval that can't reach the machine changes nothing: it can be given
// again once the machine is back.
func TestElevatedOfflineKeepsRequest(t *testing.T) {
	f := newElevatedFixture(t)
	id := f.ask(false, 200, "echo", "hi")
	set := func(off bool) { f.mu.Lock(); f.offline = off; f.mu.Unlock() }
	set(true)
	f.expect("owner", "/api/elevated/"+id+"/decision", `{"allow":true}`, 409)
	if v := f.view(); v.State != "pending" {
		t.Fatalf("%+v", v)
	}
	set(false)
	f.expect("owner", "/api/elevated/"+id+"/decision", `{"allow":true}`, 200)
	if v := f.state("succeeded"); v.Output != "hi\n" {
		t.Fatalf("output %q", v.Output)
	}
}

// A command whose run is over is stopped: nobody could answer it, and its
// earlier session no longer speaks for the task.
func TestElevatedRunOver(t *testing.T) {
	f := newElevatedFixture(t)
	path := "/api/elevated/" + f.ask(false, 200, "sleep", "300")
	f.expect("owner", path+"/decision", `{"allow":true}`, 200)
	f.state("running")
	f.env.must("POST", fmt.Sprintf("/api/tasks/%d/stop", f.task), nil, 200, nil)
	f.env.must("POST", fmt.Sprintf("/api/tasks/%d/close", f.task), map[string]string{"reason": "not needed"}, 200, nil)
	f.expect("owner", fmt.Sprintf("/api/tasks/%d/elevated", f.task), "", 404)
	f.expect("agent", path, "", 404)
	f.service.Sweep(time.Now())
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		vs, err := f.service.ForMachine(db.WithWorkViewer(t.Context(), db.WorkViewer{}), db.LocalMachine)
		if err != nil || time.Now().After(end) {
			t.Fatal("still running", err)
		}
		if vs[0].State == "stopped" {
			return
		}
	}
}

// On a shared server only the run's initiator answers, and only on a
// machine they own.
func TestElevatedShared(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.alice, "")
	var cred struct{ Token string }
	le.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, le.def), cookie: le.alice}, 200, &cred)
	f := &elevatedFixture{store: le.store, task: id, secretFixture: &secretFixture{t: t, canary: "correct horse", owner: le.alice, other: le.bob,
		agent: cred.Token, caller: fmt.Sprintf("%d:%s", dbtest.T3Connection, thread)}}
	f.start(*le.deps)
	// Bob's run on Alice's machine: nobody could approve, so it can't ask.
	_, others := le.run(t, le.alice, le.bob, "")
	mine, agent := f.caller, f.agent
	f.caller, f.agent = fmt.Sprintf("%d:%s", dbtest.T3Connection, others), le.bobAgent
	if got := f.expect("agent", "/api/elevated", fmt.Sprintf(`{"requestId":%q,"command":["id"],"root":false,"dir":"/","reason":"x"}`, uuid.New()), 409); !strings.Contains(got, "elevated_unavailable") {
		t.Fatalf("asked on another's machine: %s", got)
	}
	f.caller, f.agent = mine, agent
	path := "/api/elevated/" + f.ask(false, 200, "echo", "hi")
	f.expect("other", fmt.Sprintf("/api/tasks/%d/elevated", id), "", 404)
	f.expect("other", path+"/decision", `{"allow":true}`, 404)
	f.expect("other", fmt.Sprintf("/api/machines/%d/elevated", db.LocalMachine), `{"command":"id","root":false}`, 404)
	f.expect("agent", path+"/decision", `{"allow":true}`, 403)
	f.expect("owner", path+"/decision", `{"allow":true}`, 200)
	f.state("succeeded")
}
