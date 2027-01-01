package secretuse

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The only process launcher in this package is test-only. Both roles use
// the same pinned scratch image. No host workspace or Docker socket mounts.
type sandbox struct {
	image, platform string
}

func buildSandbox(t *testing.T) sandbox {
	t.Helper()
	platform := os.Getenv("STAGE_PROOF_PLATFORM")
	if platform == "" {
		t.Skip("run mise run check:secret-use with native Docker")
	}
	if platform != "linux/"+runtime.GOARCH {
		t.Fatal("native Docker required")
	}
	dir := t.TempDir()
	build := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-o", filepath.Join(dir, "probe"), "./testdata/probe.go")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %s", out)
	}
	tag := "stage-secret-proof-" + strings.ToLower(rand.Text())
	image := exec.CommandContext(t.Context(), "docker", "build", "--platform", platform, "-q", "-t", tag, "-f", "-", dir)
	image.Stdin = strings.NewReader("FROM scratch\nCOPY probe /probe\n")
	out, err := image.Output()
	if err != nil {
		t.Fatalf("build scratch image: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := exec.CommandContext(ctx, "docker", "image", "rm", tag).Run(); err != nil {
			t.Error("remove proof image:", err)
		}
	})
	id := strings.TrimSpace(string(out))
	if !strings.HasPrefix(id, "sha256:") {
		t.Fatal("missing image ID")
	}
	return sandbox{image: id, platform: platform}
}

func (s sandbox) process(ctx context.Context, role string) *exec.Cmd {
	name := "stage-secret-proof-" + strings.ToLower(rand.Text())
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--name", name, "--platform", s.platform,
		"--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--user=65534:65534",
		"--security-opt=no-new-privileges", "--pids-limit=32", "--memory=64m", "--ulimit=core=0",
		"--log-driver=none", "--workdir=/", "-i", s.image, "/probe", role)
	cmd.Cancel = func() error {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return exec.CommandContext(stop, "docker", "rm", "-f", name).Run()
	}
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

func (s sandbox) SandboxID() string { return s.image }
func (s sandbox) Accepts(c Command) bool {
	pinned := command()
	return same(&c, &pinned)
}

func (s sandbox) Run(ctx context.Context, c Command, input io.Reader) State {
	if !s.Accepts(c) {
		return Failed
	}
	proc := s.process(ctx, c.Args[0])
	proc.Stdin = input
	// nil Stdout and Stderr go to the null device. Never call Output here.
	if err := proc.Run(); err != nil {
		return Unknown
	}
	return Succeeded
}

func TestIsolatedDelivery(t *testing.T) {
	s := buildSandbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	proc := s.process(ctx, "agent")
	stdin, err := proc.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := proc.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = proc.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		if proc.ProcessState == nil {
			_ = proc.Wait()
		}
	}()

	// This private launch channel is the identity. The agent cannot submit
	// caller metadata, approvals or input. The owner stays in the parent.
	bound := scope()
	bound.Session.ExternalSessionID = rand.Text()
	bound.ExecutionID = rand.Text()
	bound.Sandbox = s.image
	attach, o := prepare(t, ctx, func() (Scope, bool) { return bound, true }, s)
	a, err := attach(ctx, root(bound))
	if err != nil {
		t.Fatal(err)
	}
	var transcript bytes.Buffer
	requests := json.NewDecoder(io.TeeReader(io.LimitReader(stdout, 8192), &transcript))
	requests.DisallowUnknownFields()
	replies := json.NewEncoder(io.MultiWriter(stdin, &transcript))
	sample := rand.Text()[:16] + rand.Text()[:16]
	vault := newFixture(t).open()
	saved := save(t, vault, "example", sample+sample)
	for _, want := range []State{Pending, Pending, Approval, Pending} {
		var call struct {
			ID, Key, Ref string
			Command      *Command
		}
		if err = requests.Decode(&call); err != nil {
			t.Fatal("invalid agent request")
		}
		var pending Receipt
		if call.Ref == "" {
			pending, err = a.Request(call.ID, call.Key, "verify disposable input", call.Command)
		} else if call.Command != nil {
			pending, err = a.Propose(call.Ref, *call.Command)
		}
		if err != nil || pending.State != want {
			t.Fatal("unexpected request state", err)
		}
		v := review(t, *o)
		if v.Scope != bound || v.Receipt != pending || v.Key != "example" || !same(v.Command, call.Command) {
			t.Fatal("review differs from request")
		}
		var receipt Receipt
		switch {
		case call.ID == "saved":
			decision, selectErr := o.selectSaved(v.Decision, saved)
			if selectErr != nil {
				t.Fatal(selectErr)
			}
			receipt, err = vault.use(*o, decision, vault.scope.Machine)
		case want == Pending:
			receipt, err = o.Decide(v.Decision, true, []byte(sample+sample))
		default:
			receipt, err = o.Decide(v.Decision, true, nil)
		}
		if err != nil || receipt.State == Unknown {
			t.Fatal("isolated delivery failed", err)
		}
		if err = replies.Encode(receipt); err != nil {
			t.Fatal("agent channel failed")
		}
	}
	stdin.Close()
	if requests.Decode(new(json.RawMessage)) != io.EOF {
		t.Fatal("unexpected agent output")
	}
	if err = proc.Wait(); err != nil {
		t.Fatal("agent rejected receipt", err)
	}
	if strings.Contains(transcript.String(), sample) {
		t.Fatal("input escaped into agent transcript")
	}
}
