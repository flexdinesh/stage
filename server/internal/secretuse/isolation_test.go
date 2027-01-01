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
	"slices"
	"strings"
	"testing"
	"time"
)

// The only process launcher in this package is test-only. Both roles use
// the same pinned scratch image. No host workspace or Docker socket mounts.
type sandbox struct {
	image, platform, host, home string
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
	endpoint, err := exec.CommandContext(t.Context(), "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}").Output()
	host := strings.TrimSpace(string(endpoint))
	if err != nil || !strings.HasPrefix(host, "unix:///") {
		t.Fatal("local Docker socket required")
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
	return sandbox{image: id, platform: platform, host: host, home: t.TempDir()}
}

func (s sandbox) docker(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "docker", args...)
	// No inherited proxy settings, user config, credentials or remote context.
	cmd.Env = []string{"DOCKER_HOST=" + s.host, "HOME=" + s.home}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func (s sandbox) create(ctx context.Context, role string) *exec.Cmd {
	return s.docker(ctx, "create", "--platform", s.platform, "--pull=never",
		"--network=none", "--ipc=none", "--read-only", "--cap-drop=ALL", "--user=65534:65534",
		"--security-opt=no-new-privileges", "--pids-limit=32", "--memory=64m", "--ulimit=core=0",
		"--log-driver=none", "--workdir=/", "--hostname=proof", "--env=HOME=/", "--env=HOSTNAME=proof",
		"--env=PATH=/", "-i", s.image, "/probe", role)
}

// Finish creation independently of caller cancellation. No process or
// input until we have the immutable ID for inspection, start and removal.
func (s sandbox) container(role string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := s.create(ctx, role).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (s sandbox) remove(id string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.docker(ctx, "rm", "-f", id).Run() == nil
}

// Check the daemon's effective config, including the resolved entrypoint.
// The image contains only /probe. No writable workspace or external input.
func (s sandbox) verified(ctx context.Context, id string, c Command) bool {
	var spec struct {
		ID, Image, Path, LogPath string
		Args                     []string
		Mounts                   []json.RawMessage
		State                    struct{ Status string }
		Config                   struct {
			User, WorkingDir, Hostname string
			Env                        []string
			Tty, OpenStdin             bool
		}
		HostConfig struct {
			NetworkMode, IpcMode, PidMode string
			Privileged, ReadonlyRootfs    bool
			CapAdd, CapDrop, SecurityOpt  []string
			Memory, PidsLimit             int64
			Tmpfs                         map[string]string
			LogConfig                     struct{ Type string }
			Ulimits                       []struct {
				Name       string
				Hard, Soft int64
			}
		}
	}
	out, err := s.docker(ctx, "container", "inspect", "--format", "{{json .}}", id).Output()
	if err != nil || json.Unmarshal(out, &spec) != nil {
		return false
	}
	cfg, host := spec.Config, spec.HostConfig
	slices.Sort(cfg.Env)
	return spec.ID == id && spec.Image == s.image && spec.State.Status == "created" &&
		spec.Path == c.Executable && slices.Equal(spec.Args, c.Args) && cfg.WorkingDir == c.Dir &&
		cfg.User == "65534:65534" && !cfg.Tty && cfg.OpenStdin && cfg.Hostname == "proof" &&
		slices.Equal(cfg.Env, []string{"HOME=/", "HOSTNAME=proof", "PATH=/"}) &&
		host.NetworkMode == "none" && host.IpcMode == "none" && host.PidMode == "" &&
		!host.Privileged && host.ReadonlyRootfs && len(spec.Mounts) == 0 && len(host.Tmpfs) == 0 &&
		len(host.CapAdd) == 0 && slices.Equal(host.CapDrop, []string{"ALL"}) &&
		slices.Equal(host.SecurityOpt, []string{"no-new-privileges"}) &&
		host.Memory == 64<<20 && host.PidsLimit == 32 &&
		host.LogConfig.Type == "none" && spec.LogPath == "" &&
		len(host.Ulimits) == 1 && host.Ulimits[0].Name == "core" &&
		host.Ulimits[0].Hard == 0 && host.Ulimits[0].Soft == 0
}

func (s sandbox) SandboxID() string { return s.image }
func (s sandbox) Accepts(c Command) bool {
	pinned := command()
	return same(&c, &pinned)
}

func (s sandbox) Run(ctx context.Context, c Command, input io.Reader) State {
	if ctx.Err() != nil || !s.Accepts(c) {
		return Failed
	}
	return s.deliver(ctx, s.container("consume"), command(), input)
}

func (s sandbox) deliver(ctx context.Context, id string, c Command, input io.Reader) (result State) {
	if id == "" {
		return Failed
	}
	defer func() {
		if !s.remove(id) {
			result = Unknown
		}
	}()
	if !s.verified(ctx, id, c) || ctx.Err() != nil {
		return Failed
	}
	proc := s.docker(ctx, "start", "-ai", id)
	proc.Stdin = input
	// nil Stdout and Stderr go to the null device. Never call Output here.
	err := proc.Run()
	if ctx.Err() != nil {
		return Unknown
	}
	// A client error alone says nothing about whether the probe ran.
	state, inspectErr := s.docker(ctx, "container", "inspect", "--format", "{{.State.Status}} {{.State.ExitCode}}", id).Output()
	if inspectErr != nil {
		return Unknown
	}
	switch strings.TrimSpace(string(state)) {
	case "exited 0":
		if err == nil {
			return Succeeded
		}
	case "exited 9":
		return Failed
	}
	return Unknown
}

func TestIsolatedDelivery(t *testing.T) {
	s := buildSandbox(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	id := s.container("agent")
	if id == "" {
		t.Fatal("create agent")
	}
	defer func() {
		if !s.remove(id) {
			t.Error("remove agent")
		}
	}()
	if !s.verified(ctx, id, Command{Executable: "/probe", Args: []string{"agent"}, Dir: "/"}) {
		t.Fatal("unverified agent sandbox")
	}
	proc := s.docker(ctx, "start", "-ai", id)
	var stderr bytes.Buffer
	proc.Stderr = &stderr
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
	if strings.Contains(transcript.String(), sample) || strings.Contains(stderr.String(), sample) {
		t.Fatal("input escaped into agent transcript")
	}
}

func TestProbeCommand(t *testing.T) {
	s := sandbox{image: "immutable"}
	for _, changed := range []Command{
		{Executable: "/proc/self/exe", Args: []string{"consume"}, Dir: "/"},
		{Executable: "/probe", Args: []string{"consume", ""}, Dir: "/"},
		{Executable: "/probe", Args: []string{"con", "sume"}, Dir: "/"},
		{Executable: "/probe", Args: []string{"fail"}, Dir: "/"},
		{Executable: "/probe", Args: []string{"consume"}, Dir: "/tmp"},
	} {
		input := strings.NewReader("unread")
		if s.Accepts(changed) || s.Run(t.Context(), changed, input) != Failed || input.Len() != 6 {
			t.Fatal("unreviewed command accepted")
		}
	}
}

func TestIsolatedFailures(t *testing.T) {
	s := buildSandbox(t)
	sample := rand.Text()[:16] + rand.Text()[:16]
	line := sample + sample + "\n"
	t.Setenv("PROOF_PARENT", sample)
	if slices.Contains(s.docker(t.Context(), "start").Environ(), "PROOF_PARENT="+sample) {
		t.Fatal("client inherited caller environment")
	}
	for name, flag := range map[string]string{
		"symlink":     "",
		"argv":        "",
		"writable":    "--read-only=false",
		"mutable":     "--tmpfs=/work",
		"environment": "--env=UNREVIEWED=example",
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			create := s.create(ctx, "consume")
			switch name {
			case "symlink":
				create.Args[len(create.Args)-2] = "/proc/self/exe"
			case "argv":
				create.Args = append(create.Args, "")
			default:
				create.Args = slices.Insert(create.Args, slices.Index(create.Args, s.image), flag)
			}
			out, err := create.Output()
			if err != nil {
				t.Fatal("create altered sandbox")
			}
			input := strings.NewReader(line)
			if s.deliver(ctx, strings.TrimSpace(string(out)), command(), input) != Failed || input.Len() != len(line) {
				t.Fatal("input released to altered sandbox")
			}
		})
	}
	t.Run("exit", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		c := command()
		c.Args[0] = "fail"
		if s.deliver(ctx, s.container("fail"), c, strings.NewReader(line)) != Failed {
			t.Fatal("lost confirmed probe failure")
		}
	})
	for _, name := range []string{"cancel", "timeout"} {
		t.Run(name, func(t *testing.T) {
			limit := 15 * time.Second
			if name == "timeout" {
				limit = 5 * time.Second
			}
			ctx, cancel := context.WithTimeout(t.Context(), limit)
			defer cancel()
			id := s.container("hang")
			if id == "" {
				t.Fatal("create hanging consumer")
			}
			c := command()
			c.Args[0] = "hang"
			done := make(chan State, 1)
			go func() { done <- s.deliver(ctx, id, c, strings.NewReader(line)) }()
			// Require a live second process before interrupting the client.
			ready := false
			for ctx.Err() == nil {
				top, err := s.docker(ctx, "top", id, "-eo", "pid,comm").Output()
				if err == nil && bytes.Count(top, []byte("probe")) == 2 {
					ready = true
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			// The child starts only after the parent echoed on both streams.
			// The none driver can reject logs outright. Check both channels
			// without printing Docker diagnostics or the canary.
			if ready && name == "cancel" {
				logs, _ := s.docker(ctx, "logs", id).CombinedOutput()
				metadata, err := s.docker(ctx, "container", "inspect", id).Output()
				if err != nil || bytes.Contains(logs, []byte(sample)) || bytes.Contains(metadata, []byte(sample)) {
					t.Error("could not confirm clean container metadata and logs")
				}
				cancel()
			}
			if got := <-done; !ready || got != Unknown || ctx.Err() == nil || (name == "cancel" && ctx.Err() != context.Canceled) {
				t.Fatal("did not interrupt a running process tree")
			}
			out, err := s.docker(t.Context(), "ps", "-aq", "--filter", "id="+id).Output()
			if err != nil || len(out) != 0 {
				t.Fatal("container survived interruption")
			}
		})
	}
}
