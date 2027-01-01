package serve_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/google/uuid"
)

// The disposable native consumer records invocation count only. Deliberately
// echo synthetic input on both streams, including on failure and timeout.
func TestConsumerProbe(t *testing.T) {
	if filepath.Base(os.Args[0]) != "probe" {
		return
	}
	dir, err := os.Getwd()
	if err != nil || filepath.Dir(os.Args[0]) != dir || len(os.Environ()) != 0 ||
		!slices.Equal(os.Args[2:], []string{"--", "two words", "", "$HOME"}) {
		os.Exit(2)
	}
	line, err := io.ReadAll(os.Stdin)
	if err != nil || len(line) < 2 || line[len(line)-1] != '\n' || bytes.Count(line, []byte{'\n'}) != 1 {
		os.Exit(3)
	}
	f, err := os.OpenFile("calls", os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600)
	if err != nil || syscall.Flock(int(f.Fd()), syscall.LOCK_EX) != nil {
		os.Exit(4)
	}
	if _, err := f.WriteString("."); err != nil {
		os.Exit(5)
	}
	for range 2048 {
		os.Stdout.Write(line)
		os.Stderr.Write(line)
	}
	switch line[0] {
	case 's':
		if len(line) == 4097 {
			os.Exit(0)
		}
	case 't':
		// The descendant holds the same lock until the group is killed.
		child := exec.Command("/bin/sleep", "30")
		child.ExtraFiles = []*os.File{f}
		if child.Start() == nil {
			time.Sleep(30 * time.Second)
		}
	}
	os.Exit(6)
}

func TestSecretConsumer(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("consumer requires an unprivileged Stage account")
	}
	dir := isolate(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	cmd := secretuse.Command{Executable: filepath.Join(dir, "probe"), Dir: dir,
		Args: []string{"-test.run=^TestConsumerProbe$", "--", "two words", "", "$HOME"}}
	if err := os.WriteFile(cmd.Executable, program, 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"projectId": 1, "command": cmd, "timeoutSeconds": 4,
		"sha256": fmt.Sprintf("%x", sha256.Sum256(program))})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.SecretConsumerEnv, string(raw))
	keys := filepath.Join(dir, "keys")
	if err := os.Mkdir(keys, 0700); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	if err := os.WriteFile(filepath.Join(keys, "key.1"), key, 0400); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keys, "head"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.SecretVaultEnv, fmt.Sprintf(`{"directory":%q,"keyVersion":1}`, keys))
	t.Setenv("PATH", dir)
	fake := newT3()
	i, logs := startSharedOwner(t, serve.Options{
		Config: cfg(t, filepath.Join(dir, "data"), freePort(t)), Profile: harness.ResolveProfile(false, true, os.Getenv),
		HarnessOverrides: map[string]any{t3.Kind: fake},
	})
	listener := i.ready.Listeners[0]
	task := startTask(t, fake, listener)
	h, base := httpFor(listener)
	defer h.CloseIdleConnections()
	session := db.SessionRef{ConnectionID: task.Connection(), ExternalSessionID: *task.ExternalSessionID}
	mcp := connectMCP(t, h, base+"/mcp", "")
	var cx agenttools.ContextOut
	launchMCPCall(t, mcp, "get_context", map[string]any{"callerSession": session}, &cx)
	if !cx.SecretRequestsAvailable || cx.LaunchAttempt != task.LaunchAttempt {
		t.Fatalf("consumer unavailable for project %d, attempt %d: %s", task.ProjectID, task.LaunchAttempt, logs.String())
	}
	canary := rand.Text()
	id, attempt := fmt.Sprint(task.ID), fmt.Sprint(task.LaunchAttempt)
	path := "/api/tasks/" + id + "/attempts/" + attempt + "/secret-requests"
	owner := http.Header{"Sec-Fetch-Site": {"same-origin"}}
	review := func() secretuse.HostReview {
		t.Helper()
		var out struct {
			Reviews   []secretuse.HostReview
			Available bool
		}
		(transportRequest{method: "GET", path: path + "/reviews", headers: owner}).send(t, h, base, 200, &out)
		if !out.Available || len(out.Reviews) != 1 || out.Reviews[0].ProjectID != task.ProjectID {
			t.Fatal("owner and agent disagree")
		}
		return out.Reviews[0]
	}
	decide := func(r secretuse.HostReview, allow bool, value, state string) {
		t.Helper()
		body := map[string]any{"revision": r.Revision, "decision": r.Decision, "allow": allow}
		if value != "" {
			body["value"] = value
		}
		b, _ := json.Marshal(body)
		req := transportRequest{method: "POST", path: path + "/" + r.Ref.String() + "/decision", origin: base, headers: owner, body: string(b)}
		var receipt map[string]any
		req.send(t, h, base, 200, &receipt)
		if len(receipt) != 3 || receipt["state"] != state || receipt["ref"] != r.Ref.String() {
			t.Fatalf("expected %s receipt", state)
		}
		req.send(t, h, base, 409, nil)
	}
	run := func(out any, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		env := cli.Env{Home: dir, Stdout: &stdout, Stderr: &stderr, Caller: agentctx.Caller{Session: &session}, Getenv: func(string) string { return "" }}
		if cli.Run(t.Context(), append([]string{"task", args[0], id, "--url", base, "--json", "--attempt", attempt}, args[1:]...), env) != 0 ||
			strings.Contains(stdout.String()+stderr.String(), canary) || json.Unmarshal(stdout.Bytes(), out) != nil {
			t.Fatal("CLI failure or disclosure")
		}
	}
	checkCalls := func(n int) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "calls"))
		if err != nil && !os.IsNotExist(err) || string(b) != strings.Repeat(".", n) {
			t.Fatalf("expected %d calls", n)
		}
	}
	line := "s" + canary + strings.Repeat("x", 4095-len(canary))
	for index, tc := range []struct{ value, state string }{
		{"", "denied"}, {line, "succeeded"}, {"f" + canary, "failed"}, {"t" + canary, "unknown"},
	} {
		var receipt map[string]any
		run(&receipt, append([]string{"request-secret", "--request-id", uuid.NewString(), "--key", "sample", "--purpose", "check", "--dir", dir, "--", cmd.Executable}, cmd.Args...)...)
		r := review()
		if receipt["ref"] != r.Ref.String() || r.Command == nil || !slices.Equal(r.Command.Args, cmd.Args) {
			t.Fatal("incorrect command review")
		}
		decide(r, tc.value != "", tc.value, tc.state)
		run(&receipt, "secret-status", "--ref", r.Ref.String())
		if len(receipt) != 3 || receipt["state"] != tc.state {
			t.Fatalf("expected CLI state %s", tc.state)
		}
		checkCalls(index)
	}
	f, err := os.Open(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	awaitSharedWorkflow(t, "consumer group cleanup", func() bool { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}

	req := map[string]any{"taskId": task.ID, "attempt": task.LaunchAttempt, "callerSession": session, "requestId": uuid.NewString(), "key": "sample", "purpose": "check"}
	var receipt map[string]any
	launchMCPCall(t, mcp, "request_secret", req, &receipt)
	first := review()
	if first.Command != nil || receipt["ref"] != first.Ref.String() {
		t.Fatal("expected supply only")
	}
	decide(first, true, line, "ready")
	proposal := map[string]any{"taskId": task.ID, "attempt": task.LaunchAttempt, "callerSession": session, "ref": first.Ref.String(), "command": cmd}
	launchMCPCall(t, mcp, "run_with_secret", proposal, &receipt)
	second := review()
	if second.Command == nil || second.Revision == first.Revision || second.Decision == first.Decision || receipt["state"] != "pending_approval" {
		t.Fatal("missing fresh approval")
	}
	checkCalls(3)
	decide(second, true, "", "succeeded")
	delete(proposal, "command")
	launchMCPCall(t, mcp, "get_secret_request", proposal, &receipt)
	if len(receipt) != 3 || receipt["state"] != "succeeded" || strings.Contains(logs.String(), canary) {
		t.Fatal("MCP receipt or log disclosure")
	}
	checkCalls(4)

	// Direct save, ad hoc override and reuse must reach the real private
	// pipe. The probe fails for the override and succeeds for the saved line.
	req["command"] = cmd
	readVault := transportRequest{method: "GET", path: path + "/vault", headers: owner}
	var vault secretuse.VaultList
	readVault.send(t, h, base, 200, &vault)
	direct := func() secretuse.HostReview {
		req["requestId"] = uuid.NewString()
		launchMCPCall(t, mcp, "request_secret", req, &receipt)
		return review()
	}
	use := func(r secretuse.HostReview, input map[string]any, code int) {
		t.Helper()
		input["revision"], input["decision"], input["allow"] = r.Revision, r.Decision, true
		body, _ := json.Marshal(input)
		var result secretuse.Status
		(transportRequest{method: "POST", path: path + "/" + r.Ref.String() + "/decision", headers: owner, origin: base, body: string(body)}).send(t, h, base, code, &result)
		if code == 200 && result.State != secretuse.Succeeded {
			t.Fatal("saved dispatch failed")
		}
	}
	use(direct(), map[string]any{"value": line, "save": vault.Revision}, 200)
	readVault.send(t, h, base, 200, &vault)
	if len(vault.Entries) != 1 {
		t.Fatal("missing saved metadata")
	}
	pin := vault.Entries[0]
	last, revision := vault.LastUsedAt[pin.ID], vault.Revision
	decide(direct(), true, "f"+canary, "failed")
	readVault.send(t, h, base, 200, &vault)
	if last.IsZero() || !vault.LastUsedAt[pin.ID].Equal(last) || vault.Revision != revision {
		t.Fatal("one-time override changed saved use")
	}
	use(direct(), map[string]any{"saved": pin}, 200)
	readVault.send(t, h, base, 200, &vault)
	if vault.Revision == revision || vault.Entries[0] != pin || !vault.LastUsedAt[pin.ID].After(last) {
		t.Fatal("saved use did not advance last use independently of the entry pin")
	}
	checkCalls(7)
	if strings.Contains(logs.String(), canary) {
		t.Fatal("private input reached logs")
	}
	req["key"] = "another"
	pending := direct()
	if err := os.Remove(filepath.Join(keys, "key.1")); err != nil {
		t.Fatal(err)
	}
	use(pending, map[string]any{"value": line, "save": vault.Revision}, 409)
	checkCalls(7)
	decide(pending, false, "", "denied")

	req["requestId"] = uuid.NewString()
	launchMCPCall(t, mcp, "request_secret", req, &receipt)
	stale := review()
	if err := os.Rename(cmd.Executable, cmd.Executable+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cmd.Executable, program, 0700); err != nil {
		t.Fatal(err)
	}
	launchMCPCall(t, mcp, "get_context", map[string]any{"callerSession": session}, &cx)
	if cx.SecretRequestsAvailable || cx.SecretRequestsReason == "" {
		t.Fatal("replacement still enabled")
	}
	body := fmt.Sprintf(`{"revision":%q,"decision":%q,"allow":true,"value":%q}`, stale.Revision, stale.Decision, canary)
	(transportRequest{method: "POST", path: path + "/" + stale.Ref.String() + "/decision", origin: base, headers: owner, body: body}).send(t, h, base, 409, nil)
	checkCalls(7)
}
