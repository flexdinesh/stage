package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	_ "time/tzdata" // IANA zones for /api/stats tz even without system zoneinfo

	"github.com/charmbracelet/x/term"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/schema"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/harnesses"
	"github.com/flexdinesh/stage/server/internal/instance"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/logfile"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

func main() {
	// Local database and installation-owner commands bypass the product CLI.
	if len(os.Args) > 1 && (os.Args[1] == "db" || os.Args[1] == "owner") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		runLocal := runDB
		if os.Args[1] == "owner" {
			runLocal = runOwner
		}
		code := runLocal(ctx, os.Args[2:], os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	// No args (or `serve`): the server. Anything else: the agent CLI.
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		env := cli.OSEnv()
		env.Schema = schema.MaxVersion()
		code := cli.Run(ctx, os.Args[1:], env)
		stop()
		os.Exit(code)
	}
	var args []string
	if len(os.Args) > 1 {
		args = os.Args[2:]
	}
	managed, err := run(args)
	code := exitCode(err)
	if code != 0 {
		slog.Error("fatal", "err", err, "exit", code)
	}
	// launchd cannot exclude exit codes from KeepAlive: a managed server
	// that cannot succeed by restarting exits 0 there, so it is not respawned
	// every ThrottleInterval (the log line above says why).
	if managed && runtime.GOOS == "darwin" && (code == service.ExitConflict || code == service.ExitConfig) {
		code = 0
	}
	os.Exit(code)
}

// errUsage is a bad command line (exit 2).
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

// exitCode maps a serve error: data dir or database held by another
// server 75, invalid configuration or a stopped Teams cutover 78 (neither
// is retried by systemd: a restart would only rotate SQLite's automatic
// backups), usage 2.
func exitCode(err error) int {
	var le *instance.LockedError
	var oe *store.OwnedError
	var ie *config.InvalidError
	var ce *db.TeamsCutoverError
	var ue errUsage
	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &ue):
		return 2
	case errors.As(err, &le), errors.As(err, &oe):
		return service.ExitConflict
	case errors.As(err, &ie), errors.As(err, &ce):
		return service.ExitConfig
	}
	return 1
}

// listenFlags collects repeated --listen values.
type listenFlags []string

func (l *listenFlags) String() string     { return strings.Join(*l, ",") }
func (l *listenFlags) Set(v string) error { *l = append(*l, v); return nil }

// run is `stage` or `stage serve [--listen ADDR]... [--multi-user] | --managed`.
func run(args []string) (bool, error) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var listens listenFlags
	fs.Var(&listens, "listen", "listen address, repeatable or comma-separated: host:port, unix:/abs/path.sock, or unix (the private default socket); overrides STAGE_LISTEN; default "+listen.Default)
	managed := fs.Bool("managed", false, "run as the per-user service (`stage service`): config from service.env only, the default data dir, unix listener required")
	localHarnesses := fs.Bool("local-harnesses", false, "let this foreground server run harnesses that are local processes (the managed service always may; a container never); also "+harness.LocalHarnessesEnv+"=1")
	multiUser := fs.Bool("multi-user", false, "enable shared access with email and password; overrides STAGE_MULTI_USER (managed services use service.env)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, err
		}
		return false, errUsage{err.Error()}
	}
	if fs.NArg() > 0 {
		return *managed, errUsage{fmt.Sprintf("serve: unexpected argument %q", fs.Arg(0))}
	}
	if *managed && len(listens) > 0 {
		return true, errUsage{"serve: --managed takes its listeners from service.env (STAGE_LISTEN); drop --listen"}
	}
	multiUserSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "multi-user" {
			multiUserSet = true
		}
	})
	if *managed && multiUserSet {
		return true, errUsage{"serve: --managed takes its access mode from service.env (STAGE_MULTI_USER); drop --multi-user"}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	opts := serve.Options{Logger: slog.Default(), Profile: harness.ResolveProfile(*managed, *localHarnesses, os.Getenv)}
	if !*managed && opts.Profile.Kind != harness.ProfileContainer && term.IsTerminal(os.Stdout.Fd()) {
		opts.BootstrapOutput = os.Stdout
	}
	var err error
	if *managed {
		capture, captureErr := startStartupTrace()
		if captureErr != nil {
			slog.Warn("could not start startup trace", "err", captureErr)
		}
		defer capture.Close()
		ctx = capture.Context(ctx)
		opts.Config, err = loadManaged(ctx)
		opts.Service = &serve.Service{Manager: service.ManagerKind(runtime.GOOS), Name: service.Name(runtime.GOOS)}
		if runtime.GOOS == "darwin" {
			opts.OnLocked = func() (*slog.Logger, error) { return managedLog(ctx) }
		}
	} else {
		getenv := func(key string) string {
			if key == "STAGE_MULTI_USER" && multiUserSet {
				return strconv.FormatBool(*multiUser)
			}
			return os.Getenv(key)
		}
		opts.Config, err = config.LoadFrom(getenv, listens, harnesses.Env())
	}
	if err != nil {
		return *managed, config.Invalid(err)
	}
	return *managed, serve.Run(ctx, opts)
}

func startStartupTrace() (*startuptrace.Capture, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	trace, err := startuptrace.ForHome(home, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	return trace.Start()
}

// loadManaged is the managed server's config: service.env over the
// identity's defaults (docs/service.md).
func loadManaged(ctx context.Context) (config.Config, error) {
	path, err := config.ServiceEnvPath(os.Getenv, runtime.GOOS)
	if err != nil {
		return config.Config{}, err
	}
	env := harnesses.Env()
	op := startuptrace.Begin(ctx, "config", "read service configuration", path)
	vals, err := config.ReadServiceEnv(path, env)
	op.End(err, "")
	if err != nil {
		return config.Config{}, err
	}
	op = startuptrace.Begin(ctx, "config", "load managed configuration", "")
	cfg, err := config.LoadManaged(os.Getenv, vals, env)
	op.End(err, "")
	return cfg, err
}

// managedLog (macOS) switches logging to the rotated ~/Library/Logs file
// once the data dir lock is held, and trims launchd's stderr file (panics
// only) when it grew past 1 MiB. Failing that, logs stay on stderr.
func managedLog(ctx context.Context) (*slog.Logger, error) {
	dir := config.ServiceLogDir(os.Getenv, runtime.GOOS)
	if dir == "" {
		return nil, nil
	}
	if st, err := os.Stderr.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > 1<<20 {
		if os.Stderr.Truncate(0) == nil {
			_, _ = os.Stderr.Seek(0, 0)
		}
	}
	path := filepath.Join(dir, "stage.log")
	op := startuptrace.Begin(ctx, "storage", "open service log", path)
	r, err := logfile.Open(path, logfile.DefaultMaxBytes, logfile.DefaultKeep)
	op.End(err, "")
	if err != nil {
		slog.Warn("log file; logging to stderr", "err", err)
		return nil, nil
	}
	l := slog.New(slog.NewTextHandler(r, nil))
	slog.SetDefault(l)
	return l, nil
}
