package serve_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/google/uuid"
)

// Exercise startup wiring and the desktop bridge's upstream request shape
// on an isolated 0600 socket. The disposable consumer echoes to /dev/null.
func TestSecretDesktopTransport(t *testing.T) {
	short := isolate(t)
	c := cfg(t, filepath.Join(short, "data"), "unix")
	fake := newT3()
	canary := rand.Text()
	var calls atomic.Int32
	target := func(_ context.Context, run db.HostRun) (secretuse.HostTarget, bool) {
		return secretuse.HostTarget{ID: "echo", Command: secretuse.Command{Executable: "/bin/cat", Args: []string{}, Dir: "/"},
			Run: func(ctx context.Context, in io.Reader) secretuse.State {
				calls.Add(1)
				cmd := exec.CommandContext(ctx, "/bin/cat")
				cmd.Stdin, cmd.Dir, cmd.Env = in, "/", []string{}
				if err := cmd.Run(); err != nil {
					return secretuse.Failed
				}
				return secretuse.Succeeded
			}}, run.Personal
	}
	i, logs := startSharedOwner(t, serve.Options{Config: c, HarnessOverrides: map[string]any{t3.Kind: fake}, SecretTarget: target})
	listener := i.ready.Listeners[0]
	task := startTask(t, fake, listener)
	h, base := httpFor(listener)
	defer h.CloseIdleConnections()
	path := fmt.Sprintf("/api/tasks/%d/attempts/%d/secret-requests", task.ID, task.LaunchAttempt)
	caller := http.Header{"Stage-Caller-Session": {fmt.Sprintf("%d:%s", *task.ConnectionID, *task.ExternalSessionID)}}
	var status secretuse.Status
	body := fmt.Sprintf(`{"requestId":%q,"key":"sample","purpose":"verify","command":{"executable":"/bin/cat","args":[],"dir":"/"}}`, uuid.New())
	(transportRequest{method: "POST", path: path, headers: caller, body: body}).send(t, h, base, 200, &status)
	read := transportRequest{method: "GET", path: path + "/reviews", host: "stage.invalid"}
	read.send(t, h, base, 403, nil)
	read.headers = http.Header{api.DesktopHeader: {"stage"}}
	var list struct{ Reviews []secretuse.HostReview }
	read.send(t, h, base, 200, &list)
	if len(list.Reviews) != 1 || list.Reviews[0].Ref != status.Ref {
		t.Fatal("missing desktop review")
	}
	r := list.Reviews[0]
	var detail struct{ ReviewID string }
	taskPath := fmt.Sprintf("/api/tasks/%d", task.ID)
	(transportRequest{method: "GET", path: taskPath, host: read.host, headers: read.headers}).send(t, h, base, 200, &detail)
	if detail.ReviewID == "" || detail.ReviewID != r.ReviewID {
		t.Fatal("missing owner review indicator")
	}
	write := transportRequest{method: "POST", path: path + "/" + r.Ref.String() + "/decision", host: read.host, headers: read.headers,
		body: fmt.Sprintf(`{"decision":%q,"revision":%q,"allow":true,"value":%q}`, r.Decision, r.Revision, canary)}
	write.send(t, h, base, 200, &status)
	write.send(t, h, base, 409, nil)
	var receipt map[string]any
	(transportRequest{method: "GET", path: path + "/" + r.Ref.String(), headers: caller}).send(t, h, base, 200, &receipt)
	if status.State != secretuse.Succeeded || calls.Load() != 1 || len(receipt) != 3 || receipt["state"] != "succeeded" || strings.Contains(logs.String(), canary) {
		t.Fatal("unexpected delivery, replay or disclosure")
	}
}
