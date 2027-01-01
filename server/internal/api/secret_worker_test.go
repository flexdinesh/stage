package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/testdir"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// The native fixture records only invocation count. Echo both streams to
// check that neither becomes a channel result or diagnostic.
func TestWorkerStdin(t *testing.T) {
	if filepath.Base(os.Args[0]) != "stdin-probe" {
		return
	}
	line, err := io.ReadAll(os.Stdin)
	if err != nil || len(os.Environ()) != 0 || !bytes.HasPrefix(line, []byte("synthetic-")) || !bytes.HasSuffix(line, []byte("\n")) {
		os.Exit(2)
	}
	os.Stdout.Write(line)
	os.Stderr.Write(line)
	f, err := os.OpenFile("calls", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(3)
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX) != nil {
		os.Exit(5)
	}
	_, err = f.WriteString(".")
	if err != nil {
		os.Exit(4)
	}
	if bytes.HasPrefix(line, []byte("synthetic-wait-")) {
		time.Sleep(30 * time.Second)
	}
	f.Close()
	os.Exit(0)
}

type consumerHost struct{ *remote.Host }

func (h consumerHost) Snapshot(ctx context.Context) (workerchan.Ready, error) {
	r, err := h.Host.Snapshot(ctx)
	r.Kinds = []string{t3.Kind}
	return r, err
}

func TestWorkerSecretDelivery(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("unprivileged consumer required")
	}
	ctx := t.Context()
	le := newLiveEnv(t)
	d := *le.deps
	join := func(label string) db.MachineGrant {
		p, err := le.store.CreateTeamPairing(ctx, db.JoinScope{TeamID: le.def, IssuerUserID: le.bobID}, label, nil)
		if err != nil {
			t.Fatal(err)
		}
		g, err := le.store.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Shared: true, Label: label, Fingerprint: program.ID(label)})
		return mustValue(t, g, err)
	}
	grant, other := join("worker"), join("other")
	id := grant.MachineID
	sw, err := le.store.SwitchInstance(ctx, id, harness.Descriptor{Kind: t3.Kind, Name: "T3"}, "private-test", "test", 0)
	conn := mustValue(t, sw, err).New
	local := machine.NewLocal(id, harness.Profile{Kind: harness.ProfileServer, LocalProcesses: true}, nil)
	adapter := t3.NewConnectionAdapter(le.calls, conn)
	local.Install(conn, conn, adapter)
	root := "/work/remote"
	ext := le.fake.AddProject("Remote", root)
	if _, err := le.store.RefreshWorkspaces(ctx, conn, []execution.WorkspaceInfo{{ID: ext.ID, Title: "Remote", WorkspaceRoot: root}}); err != nil {
		t.Fatal(err)
	}
	hub := workerchan.NewHub(ctx, workerchan.Options{})
	hub.SetConnectionOwner(le.store.ConnectionMachine)
	hub.SetCallbackKinds([]string{remote.KindCheckpointSave, remote.KindLaunchImage, remote.KindObservation})
	if err := le.engine.Connections.Machines().Add(remote.NewMachine(id, hub, func(int64) []int64 { return []int64{conn} })); err != nil {
		t.Fatal(err)
	}
	task := le.task(t, le.bob, conn, db.WorkspaceID(conn, ext.ID, root), "")
	record, err := le.store.GetTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	d.Channels = hub
	// Enable a real local catalog for the same owner. Its revision and entry
	// must be useless on the worker even for the same public key.
	localTask, _ := le.run(t, le.alice, le.bob, "")
	main := &secretFixture{t: t, canary: rand.Text(), owner: le.bob,
		path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", localTask)}
	d.Secrets, err = secretuse.NewService(ctx, le.store, le.auth.StartAccess, main.provider, d.Engine.Connections.ProposalSession)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := testVaultKeys(t)
	closeVault, err := d.Secrets.EnableVault(testdir.Short(t), fmt.Sprintf(`{"directory":%q,"keyVersion":1}`, keys))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeVault)
	le.h = api.NewRouter(d)
	dir := testdir.Short(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	cmd := program.Command{Executable: filepath.Join(dir, "stdin-probe"), Dir: dir, Args: []string{"-test.run=^TestWorkerStdin$"}}
	if err := os.WriteFile(cmd.Executable, image, 0700); err != nil {
		t.Fatal(err)
	}
	canary := main.canary
	var accepts atomic.Int32
	var disconnect atomic.Bool
	var wrongExecution atomic.Bool
	// Record neither tokens nor private data, even on failure.
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			if bytes.Contains(b, []byte(canary)) {
				t.Error("input in worker request")
			}
			r.Body = io.NopCloser(bytes.NewReader(b))
			if r.URL.Path == program.UsePath {
				accepts.Add(1)
				if disconnect.Swap(false) {
					hub.Close(id)
					return
				}
				// A different authenticated registration cannot accept a pending call.
				forged := r.Clone(r.Context())
				forged.Body = io.NopCloser(bytes.NewReader(b))
				forged.Header.Set("Authorization", "Bearer "+other.Token)
				rr := httptest.NewRecorder()
				le.h.ServeHTTP(rr, forged)
				if rr.Code != 409 {
					t.Error("other machine accepted")
				}
				if wrongExecution.Swap(false) {
					var in program.Accept
					_ = json.Unmarshal(b, &in)
					in.Execution = rand.Text()
					invalid, _ := json.Marshal(in)
					r.Body = io.NopCloser(bytes.NewReader(invalid))
					le.h.ServeHTTP(w, r)
					return
				}
				recorder := httptest.NewRecorder()
				le.h.ServeHTTP(recorder, r)
				if recorder.Code != 200 || !strings.Contains(recorder.Header().Get("Cache-Control"), "no-store") || bytes.Contains(recorder.Body.Bytes(), []byte(canary)) {
					t.Error("unsafe worker response", recorder.Code)
				}
				replay := r.Clone(r.Context())
				replay.Body = io.NopCloser(bytes.NewReader(b))
				rr = httptest.NewRecorder()
				le.h.ServeHTTP(rr, replay)
				if rr.Code != 409 {
					t.Error("worker replay accepted")
				}
				w.Header().Set("Content-Type", recorder.Header().Get("Content-Type"))
				w.WriteHeader(recorder.Code)
				w.Write(recorder.Body.Bytes())
				return
			}
		}
		le.h.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	policy := program.WorkerPolicy{Policy: program.Policy{Project: record.ProjectID, Team: le.def, Account: le.bobID, Command: cmd, SHA256: fmt.Sprintf("%x", sha256.Sum256(image)), Timeout: 10}, Machine: id, Registration: workerchan.Registration(grant.Token), Origin: server.URL}
	raw, _ := json.Marshal(policy)
	if d.Secrets.EnableWorker(hub, "http://127.0.0.1", string(raw)) == nil {
		t.Fatal("insecure origin")
	}
	if err := d.Secrets.EnableWorker(hub, server.URL, string(raw)); err != nil {
		t.Fatal(err)
	}
	main.serve(d)
	var vault secretuse.VaultList
	if json.Unmarshal([]byte(main.expect("owner", "/vault", "", 200)), &vault) != nil {
		t.Fatal("missing local vault")
	}
	create := fmt.Sprintf(`{"action":"create","revision":%q,"name":"sample","value":%q}`, vault.Revision, main.canary)
	if json.Unmarshal([]byte(main.expect("owner", "/vault", create, 200)), &vault) != nil || len(vault.Entries) != 1 {
		t.Fatal("missing local entry")
	}
	cfg := filepath.Join(dir, "worker", worker.ConfigFile)
	if err := worker.SaveConfig(cfg, worker.Config{Schema: worker.ConfigSchema, URL: server.URL, MachineID: id, Token: grant.Token}); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": dir, "XDG_RUNTIME_DIR": dir, "STAGE_DATA_DIR": dir}
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	life, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	online := make(chan struct{}, 8)
	go func() {
		done <- worker.Run(life, worker.RunOptions{ConfigPath: cfg, Logger: log, HTTP: server.Client(), Getenv: func(k string) string { return env[k] }, Consumer: string(raw), Harnesses: le.engine.Connections.Harnesses(),
			MinBackoff: time.Millisecond * 20, MaxBackoff: time.Millisecond * 50,
			Host: func(int64, workerchan.Upcall) worker.Host { return consumerHost{remote.NewHost(local)} },
			OnState: func(s worker.State) {
				if s.State == worker.StateOnline {
					select {
					case online <- struct{}{}:
					default:
					}
				}
			}})
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("worker did not stop")
			return
		}
		if strings.Contains(logs.String(), canary) {
			t.Error("input in worker logs")
		}
	})
	wait := func() {
		t.Helper()
		select {
		case <-online:
		case <-time.After(8 * time.Second):
			t.Fatal("worker offline")
		}
	}
	wait()
	got := le.do(t, call{method: "POST", path: startPath(task), cookie: le.bob}, 200, nil)
	if got["state"] != "running" {
		t.Fatal("launch failed", got["state"])
	}
	f := &secretFixture{t: t, canary: canary, owner: le.bob, other: le.alice, agent: le.bobAgent, caller: fmt.Sprintf("%d:%s", conn, got["externalSessionId"]), path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", task)}
	f.serve(d)
	request := func() secretuse.HostReview {
		b, _ := json.Marshal(cmd)
		f.receipt(f.expect("agent", "", strings.Replace(f.request(true), commandJSON, string(b), 1), 200), "pending_input")
		r := f.review()
		if r.MachineID != id || r.Target != program.ID(string(raw)) || !r.Worker || r.VaultEnabled {
			t.Fatal("wrong review target")
		}
		return r
	}
	decide := func(r secretuse.HostReview, want int) string {
		return f.expect("owner", "/"+r.Ref.String()+"/decision", decisionJSON(r, true, "synthetic-"+canary), want)
	}
	r := request()
	f.expect("owner", "/vault", "", 409)
	f.expect("owner", "/vault", create, 409)
	pin, _ := json.Marshal(vault.Entries[0])
	decision := "/" + r.Ref.String() + "/decision"
	f.expect("owner", decision, strings.TrimSuffix(decisionJSON(r, true, "synthetic-"+canary), "}")+fmt.Sprintf(`,"save":%q}`, vault.Revision), 409)
	f.expect("owner", decision, strings.TrimSuffix(decisionJSON(r, true, ""), "}")+`,"saved":`+string(pin)+"}", 409)
	if accepts.Load() != 0 || main.calls.Load() != 0 {
		t.Fatal("saved use escaped its local scope")
	}
	f.receipt(decide(r, 200), "succeeded")
	decide(r, 409)
	if accepts.Load() != 1 {
		t.Fatal("replayed use")
	}
	r = request()
	local.Install(conn, conn, adapter)
	decide(r, 409)
	r = request()
	hub.Close(id)
	wait()
	decide(r, 409)
	r = request()
	disconnect.Store(true)
	f.receipt(decide(r, 200), "unknown")
	wait()
	f.receipt(f.expect("agent", "/"+r.Ref.String(), "", 200), "unknown")
	r = request()
	wrongExecution.Store(true)
	f.receipt(decide(r, 200), "unknown")
	calls := filepath.Join(dir, "calls")
	// Cancel a running native process on loss of the active adapter, then
	// on disconnect. In either case a lost acknowledgement is terminal.
	for i := range 2 {
		r = request()
		result := make(chan string, 1)
		go func() {
			_, body := f.send("owner", "/"+r.Ref.String()+"/decision", decisionJSON(r, true, "synthetic-wait-"+canary))
			result <- body
		}()
		deadline := time.Now().Add(8 * time.Second)
		for {
			b, _ := os.ReadFile(calls)
			if len(b) == i+2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("native consumer never started")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if i == 0 {
			local.Install(conn, conn, adapter)
		} else {
			hub.Close(id)
			wait()
		}
		select {
		case body := <-result:
			f.receipt(body, "unknown")
		case <-time.After(5 * time.Second):
			t.Fatal("delivery not cancelled")
		}
		file, err := os.Open(calls)
		if err != nil {
			t.Fatal(err)
		}
		for syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			if time.Now().After(deadline) {
				file.Close()
				t.Fatal("consumer survived cancellation")
			}
			time.Sleep(10 * time.Millisecond)
		}
		file.Close()
		decide(r, 409)
	}
	r = request()
	if err := os.Rename(cmd.Executable, cmd.Executable+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cmd.Executable, image, 0700); err != nil {
		t.Fatal(err)
	}
	decide(r, 409)
	b, _ := os.ReadFile(calls)
	if string(b) != "..." || accepts.Load() != 5 {
		t.Fatal("unexpected consumer count")
	}
	if err := filepath.WalkDir(worker.Dir(cfg), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte(canary)) {
				t.Error("private value persisted on worker")
			}
			return err
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
