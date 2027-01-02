package packages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// callTimeout bounds each part of a check: the version, the service, the
// sign-in.
const callTimeout = 10 * time.Second

// CheckTimeout is how long List takes at most, the login shell included.
const CheckTimeout = 35 * time.Second

// Machine reads the packages of the machine this process runs on.
type Machine struct {
	Packages []Package
	// Tools finds the binaries and the PATH they run with.
	Tools toolpath.Tools
	// Timeout overrides callTimeout (tests).
	Timeout time.Duration
}

// List is every package with its state now. It changes nothing on the machine.
func (m *Machine) List(ctx context.Context) []Status {
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	m.Tools.Refresh()
	out := make([]Status, len(m.Packages))
	var wg sync.WaitGroup
	for i, p := range m.Packages {
		wg.Go(func() { out[i] = m.check(ctx, p) })
	}
	wg.Wait()
	return out
}

func (m *Machine) check(ctx context.Context, p Package) Status {
	path := ""
	if p.Find != nil {
		path = p.Find(m.Tools.LookPath)
	} else if found, err := m.Tools.LookPath(p.Bin); err == nil {
		path = found
	}
	s := p.status(path, m.Tools)
	if path == "" {
		return s
	}
	c := CLI{Bin: path, Tools: m.Tools}
	unknown := func(what string, err error) Status {
		s.State = Unknown
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("it did not answer in time")
		}
		s.Problem = fmt.Sprintf("Stage can't read %s of %s: %v.", what, p.Name, err)
		return s
	}
	version, err := bounded(ctx, m.Timeout, c, readVersion)
	if err != nil {
		return unknown("the version", err)
	}
	s.Version = version
	if p.Start != nil {
		if running, err := bounded(ctx, m.Timeout, c, p.Start.Running); err != nil {
			return unknown("the service", err)
		} else if !running {
			s.State = Stopped
			return s
		}
	}
	if p.SignIn != nil {
		if in, err := bounded(ctx, m.Timeout, c, p.SignIn.SignedIn); err != nil {
			return unknown("the sign-in", err)
		} else if !in {
			s.State = SignedOut
			return s
		}
	}
	s.State = Ready
	return s
}

func bounded[T any](ctx context.Context, d time.Duration, c CLI, read func(context.Context, CLI) (T, error)) (T, error) {
	if d == 0 {
		d = callTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return read(ctx, c)
}

// CLI is a package's binary on this machine.
type CLI struct {
	Bin   string
	Tools toolpath.Tools
}

func (c CLI) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.Bin, args...)
	// Not Stage's folder: a version manager's shim reads the settings there.
	cmd.Dir, _ = os.UserHomeDir()
	cmd.Env = toolpath.Env(os.Environ(), c.Tools.PATH(), filepath.Dir(c.Bin))
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// Output is what the binary prints for args.
func (c CLI) Output(ctx context.Context, args ...string) (string, error) {
	var out bytes.Buffer
	cmd := c.command(ctx, args...)
	cmd.Stdout = &out
	err := ended(ctx, cmd.Run())
	return out.String(), err
}

// Succeeds reports whether the binary exits 0 for args. What it prints is
// discarded unread.
func (c CLI) Succeeds(ctx context.Context, args ...string) (bool, error) {
	err := ended(ctx, c.command(ctx, args...).Run())
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return err == nil, err
}

func ended(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

var versionText = regexp.MustCompile(`\d+\.\d+[0-9A-Za-z.+-]*`)

func readVersion(ctx context.Context, c CLI) (string, error) {
	out, err := c.Output(ctx, "--version")
	if err != nil {
		return "", err
	}
	return versionText.FindString(out), nil
}
