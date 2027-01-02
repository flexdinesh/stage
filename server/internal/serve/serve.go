// Package serve runs the Stage server process: it owns the data dir, opens
// every configured listener, and serves one set of handlers, store and
// background runtime on all of them (docs/runtime.md).
package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/instance"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
	"github.com/flexdinesh/stage/server/internal/updates"
)

// ShutdownTimeout lets in-flight launches (bounded at 90s) record their
// session: a kill mid-launch leaves the task failed with the outcome unknown.
// Service managers' stop timeouts (compose stop_grace_period) must exceed it.
const ShutdownTimeout = 100 * time.Second

// Options configure Run.
type Options struct {
	// SecretTarget overrides the configured provider for embedding and tests.
	SecretTarget secretuse.Provider
	Config       config.Config
	// BootstrapOutput designates private foreground output. When absent, and
	// always for managed services and containers, use a separate private file.
	BootstrapOutput io.Writer
	// HarnessOverrides injects machine-local dependencies keyed by kind in tests.
	HarnessOverrides map[string]any
	Logger           *slog.Logger
	// Ready, when set, is called once every listener serves.
	Ready func(Ready)
	// ShutdownTimeout overrides ShutdownTimeout (tests).
	ShutdownTimeout time.Duration
	// Service, when set, marks this process as the per-user service
	// (`stage serve --managed`) in the data dir's holder record.
	Service *Service
	// Profile is the machine profile (harness.ResolveProfile): which
	// harnesses this server may host. Zero is a foreground server that runs
	// no local processes.
	Profile harness.Profile
	// OnLocked, when set, runs once the data dir lock is held and before
	// anything else; a non-nil logger it returns replaces Logger (the macOS
	// managed log file, which a losing process must never rotate).
	OnLocked func() (*slog.Logger, error)
	// UpdateSource is where worker updates read releases and commits
	// (nil: GitHub, docs/adr/0015-worker-updates.md).
	UpdateSource updates.GitHub
	// SkillSource sends the requests for shared skills to GitHub (nil: the
	// network; tests).
	SkillSource http.RoundTripper
	// UpdateMain is the build workers are compared with (zero: this
	// binary's; tests).
	UpdateMain updates.Build
}

// Service names the manager supervising a managed server.
type Service struct {
	Manager string // "systemd" | "launchd"
	Name    string // unit name or launchd label
}

// Ready describes a serving instance.
type Ready struct {
	DataDir   string        // canonical
	Listeners []listen.Addr // resolved
	AgentURL  string        // owner-private local agent endpoint, when shared
	Meta      instance.Meta
}

// Run serves until ctx ends, then shuts down gracefully. Order:
//  1. lock the data dir (a second server on it, on any address, exits here)
//  2. open every listener (a failed bind closes the others; the database
//     is not touched yet)
//  3. open the engine STAGE_DATABASE_URL selects (SQLite in the data dir,
//     or Postgres: opening and its ownership lock bounded at 30s, held
//     elsewhere 75), refuse a schema newer than this binary (78), back it
//     up when migrations are pending, migrate, compose harnesses, recover launching
//     tasks and start the background loops
//  4. serve all listeners, then notify READY=1 (systemd)
//
// Shutdown: STOPPING=1, background loops and notification streams end, the
// HTTP server drains for up to ShutdownTimeout, then harness clients and the database
// close, sockets are removed with their locks released, and the data dir
// lock is released last.
func Run(ctx context.Context, o Options) error {
	if len(o.Config.Listen) == 0 {
		return errors.New("serve: no listen address")
	}
	var cleanup cleanups
	defer cleanup.run()

	h, err := openHost(ctx, o, &cleanup)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	cleanup.add(stop)
	st, err := openStorage(ctx, h, &cleanup)
	if err != nil {
		return err
	}
	access, err := openAccess(ctx, h, st.db, &cleanup)
	if err != nil {
		return err
	}
	h.cfg.PublicURL = access.publicURL // the canonical one from here on
	rt, err := startRuntime(ctx, stop, o, h, access, st.db, &cleanup)
	if err != nil {
		return err
	}
	return serveUntilDone(ctx, stop, o, h, access, rt, newHandler(o, h, access, rt), st.lease)
}

// cleanups are what the startup stages opened. Each stage adds a cleanup as
// soon as it holds the resource, so any exit from Run, a failed stage
// included, releases exactly what was opened, newest first.
type cleanups []func()

func (c *cleanups) add(fn func()) { *c = append(*c, fn) }

func (c *cleanups) run() {
	for _, fn := range *c {
		defer fn() // last in, first out, and past a panicking one
	}
}

// serveUntilDone serves handler on every listener, reports readiness, waits
// for ctx, a listener failure or lost database ownership, then calls stop
// (which ends ctx) and drains the HTTP server. The caller's cleanups follow.
func serveUntilDone(ctx context.Context, stop context.CancelFunc, o Options, h *host, a *accessMode, rt *workRuntime, handler http.Handler, lease store.Lease) error {
	logger := h.logger
	untracedCtx := startuptrace.Without(ctx)
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(l net.Listener) context.Context { return a.listenerContext(untracedCtx, l) }}
	errCh := make(chan error, len(h.listeners)+2)
	for _, l := range h.listeners {
		go func() { errCh <- srv.Serve(l) }()
		logger.Info("listening", "addr", l.Spec.String())
	}
	if a.localAgent != nil {
		go func() { errCh <- srv.Serve(a.localAgent) }()
		logger.Info("local agent socket ready", "url", a.agentURL)
	}
	if a.control != nil {
		rt.loops.Go(func() { errCh <- a.control.Serve(ctx) })
		announceShared(o, a.control, h.cfg.DataDir, a.state, a.setup, logger)
	}
	if err := instance.Notify("READY=1"); err != nil {
		logger.Warn("readiness notification", "err", err)
	}
	if o.Ready != nil {
		o.Ready(Ready{DataDir: h.cfg.DataDir, Listeners: h.addrs, AgentURL: a.agentURL, Meta: h.meta})
	}
	var serveErr error
	select {
	case serveErr = <-errCh:
	case <-ctx.Done():
	case <-lease.Lost():
		logger.Error("database ownership lost")
		serveErr = store.ErrOwnershipLost
	}
	_ = instance.Notify("STOPPING=1")
	stop()
	timeout := o.ShutdownTimeout
	if timeout <= 0 {
		timeout = ShutdownTimeout
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	shutdownErr := srv.Shutdown(shutdownCtx)
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	if shutdownErr != nil && !errors.Is(shutdownErr, http.ErrServerClosed) {
		return shutdownErr
	}
	logger.Info("stopped")
	return nil
}

// migrate refuses a database newer than this binary (exit 78). Before
// migrating a non-empty database it calls the engine's backup port and
// stops on a backup error.
func migrate(ctx context.Context, eng store.Engine, logger *slog.Logger) error {
	m := eng.Migrator()
	cur, err := m.Current(ctx)
	if err != nil {
		return err
	}
	known := m.Max()
	if cur > known {
		return config.Invalid(&db.SchemaTooNewError{Current: cur, Known: known})
	}
	if cur > 0 && cur < known {
		path, err := eng.Backup().Backup(ctx, cur, time.Now())
		if err != nil {
			return fmt.Errorf("refusing to migrate schema %d to %d: %w", cur, known, err)
		}
		if path != "" {
			logger.Info("database backup", "path", path, "schema", cur, "migrating_to", known)
		}
	}
	return m.Up(ctx)
}

// sweepStagedAttachments hourly deletes uploads never attached or sent
// within 24h (abandoned new-task drafts and follow-ups).
func sweepStagedAttachments(ctx context.Context, store *db.Store, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := store.SweepStagedAttachments(ctx, 24*time.Hour); err != nil && ctx.Err() == nil {
			log.Warn("sweep staged attachments", "err", err)
		} else if n > 0 {
			log.Info("swept staged attachments", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// notificationRetention: inbox entries older than this are pruned hourly.
const notificationRetention = 30 * 24 * time.Hour

// pruneNotifications hourly deletes inbox entries past notificationRetention,
// calling signal when it deleted any.
func pruneNotifications(ctx context.Context, store *db.Store, log *slog.Logger, signal func()) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if n, err := store.PruneNotifications(ctx, notificationRetention); err != nil && ctx.Err() == nil {
			log.Warn("prune notifications", "err", err)
		} else if n > 0 {
			log.Info("pruned notifications", "count", n)
			signal()
		}
		if err := store.PruneInactivePushBindings(ctx); err != nil && ctx.Err() == nil {
			log.Warn("prune inactive push bindings", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// updateSource is src, or GitHub, with GH_TOKEN or GITHUB_TOKEN when set
// (the repository is public: no token is needed).
func updateSource(src updates.GitHub) updates.GitHub {
	if src != nil {
		return src
	}
	token := os.Getenv("GH_TOKEN")
	if token == "" {
		token = os.Getenv("GITHUB_TOKEN")
	}
	return install.NewGitHub(token)
}
