package t3setup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// Why auto-pair is unavailable.
const (
	ReasonNotLocal    = "not_local"     // the T3 URL is not a loopback address
	ReasonCLINotFound = "cli_not_found" // no t3 CLI on this machine
	ReasonFake        = "fake"          // the in-memory fake T3 client
)

// AutoPairTimeout bounds one `t3 auth pairing create`.
const AutoPairTimeout = 15 * time.Second

// Runner runs bin with args and returns its stdout; a failure's error
// carries its stderr.
type Runner func(ctx context.Context, bin string, args []string) ([]byte, error)

// Local is auto-pair's machine-local work: finding and running the t3 CLI
// on the machine T3 runs on.
type Local interface {
	// FindCLI is the t3 CLI ("" when none).
	FindCLI() string
	// Rescan re-reads where CLIs are found (rate limited), so a CLI
	// installed after Stage started is found without a restart.
	Rescan()
	// Run runs bin with args (see Runner).
	Run(ctx context.Context, bin string, args []string) ([]byte, error)
}

// LocalCLI is Local on this process's machine.
type LocalCLI struct {
	// Bin is T3_BIN: the only CLI considered when set.
	Bin string
	// Exec runs the CLI; nil = os/exec.
	Exec Runner
	// Tools finds the CLI and supplies its process PATH.
	Tools toolpath.Tools
	// LookPath overrides the machine tool lookup in tests.
	LookPath func(file string) (string, error)
}

func (l *LocalCLI) tools() toolpath.Tools {
	if l.Tools != nil {
		return l.Tools
	}
	return toolpath.Process()
}

// AutoPair is whether the auto-pair setup action can work.
type AutoPair struct {
	Available bool
	Reason    string // "" when available
	Bin       string // the t3 CLI found (when available)
}

// autoPair: available when the client is real, the T3 URL is loopback and
// a t3 CLI is found. rescan: look again after a rescan when none is found.
func (s *Service) autoPair(rescan bool) AutoPair {
	switch {
	case s.o.Fake:
		return AutoPair{Reason: ReasonFake}
	case !IsLoopbackURL(s.Endpoint().URL):
		return AutoPair{Reason: ReasonNotLocal}
	}
	bin := s.o.Local.FindCLI()
	if bin == "" && rescan {
		s.o.Local.Rescan()
		bin = s.o.Local.FindCLI()
	}
	if bin == "" {
		return AutoPair{Reason: ReasonCLINotFound}
	}
	return AutoPair{Available: true, Bin: bin}
}

// IsLoopbackURL reports whether u's host is localhost or a loopback IP
// (127.0.0.0/8, ::1).
func IsLoopbackURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	h := strings.ToLower(p.Hostname())
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// FindCLI resolves T3_BIN when set, or t3 on the machine's PATH.
func (l *LocalCLI) FindCLI() string {
	name := l.Bin
	if name == "" {
		name = "t3"
	}
	look := l.LookPath
	if look == nil {
		look = l.tools().LookPath
	}
	path, err := look(name)
	if err != nil {
		return ""
	}
	return path
}

// Rescan re-reads the login shell's PATH (see toolpath.Tools.Refresh).
func (l *LocalCLI) Rescan() { l.tools().Refresh() }

// PairingArgs are the `t3` arguments that mint a pairing code for stage.
func PairingArgs(clientName string) []string {
	args := []string{"auth", "pairing", "create", "--json", "--label", t3.PairingLabel(clientName), "--ttl", "5m"}
	for _, sc := range t3.FullAccessScopes() {
		args = append(args, "--scope", sc)
	}
	return args
}

// AutoPair mints a pairing code with the local t3 CLI and redeems it (see
// Pair). 409 when auto-pair is unavailable; 502 when T3 is not answering
// (nothing is minted) or the CLI or the pairing fails.
func (s *Service) AutoPair(ctx context.Context) (Paired, error) {
	ap := s.autoPair(true)
	if !ap.Available {
		return Paired{}, contract.Conflict("%s", unavailableMessage(ap.Reason, s.Endpoint().URL))
	}
	// A code minted for a T3 that is not answering could not be redeemed.
	if p := s.o.Client.Probe(ctx); !p.Reachable {
		return Paired{}, pairErr("no T3 server answered at %s (%s); start it and try again", s.Endpoint().URL, orNoAnswer(p.Err))
	}
	rctx, cancel := context.WithTimeout(ctx, AutoPairTimeout)
	out, err := s.o.Local.Run(rctx, ap.Bin, PairingArgs(s.o.ClientName))
	cancel()
	if err != nil {
		return Paired{}, pairErr("t3 auth pairing create failed: %v", err)
	}
	var res struct {
		Credential string `json:"credential"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &res); err != nil {
		return Paired{}, pairErr("t3 auth pairing create: unexpected output: %s", truncate(strings.TrimSpace(string(out)), 200))
	}
	if res.Credential == "" {
		return Paired{}, pairErr("t3 auth pairing create returned no credential")
	}
	return s.Pair(ctx, res.Credential)
}

func unavailableMessage(reason, t3URL string) string {
	switch reason {
	case ReasonFake:
		return "auto-pair is not available with the fake T3 client"
	case ReasonNotLocal:
		return fmt.Sprintf("auto-pair needs T3 on this machine, and %s is not a loopback address; pair with a code from `t3 pair` on the T3 host", t3URL)
	}
	return "auto-pair needs the t3 CLI, which was not found on this machine (set T3_BIN); pair with a code from `t3 pair`"
}

// Run puts the CLI directory first on PATH so script shims find sibling runtimes.
func (l *LocalCLI) Run(ctx context.Context, bin string, args []string) ([]byte, error) {
	if l.Exec != nil {
		return l.Exec(ctx, bin, args)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = toolpath.Env(os.Environ(), l.tools().PATH(), filepath.Dir(bin))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := truncate(strings.TrimSpace(stderr.String()), 300); msg != "" {
			return nil, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func orNoAnswer(reason string) string {
	if reason == "" {
		return "no answer"
	}
	return reason
}
