package serve

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/ownercontrol"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

// accessMode is who may use this server and how: personal or shared.
type accessMode struct {
	state     store.InstallationAccess
	policy    *guard.Policy
	publicURL string // STAGE_PUBLIC_URL, canonical when shared
	gate      *workGate

	// Shared access only; zero in personal mode.
	api        *api.Access
	control    *ownercontrol.Server
	localAgent *listen.Listener // owner-private agent socket
	agentURL   string
	setup      auth.Link
	// startAccess authorizes starts at their destination (#898).
	startAccess db.StartAccess
}

// workGate holds background work until launching tasks are recovered: at
// startup, or on a pending shared server once the first admin claims it.
type workGate struct {
	// recoverLaunching is bound late: the claim callback (openAccess) exists
	// before the engine it recovers, and the engine needs the access mode.
	// startWork sets it before any listener serves, so before any claim.
	recoverLaunching func()
	opened           chan time.Time
}

func newWorkGate() *workGate { return &workGate{opened: make(chan time.Time, 1)} }

// open recovers launching tasks before runners or product requests can act
// on them, then releases the runners. It is called once: at startup, or by
// the successful claim after commit. at is the claim time (zero: personal).
func (g *workGate) open(at time.Time) {
	g.recoverLaunching()
	g.opened <- at
}

// openAccess settles personal or shared access and, when shared, opens the
// private agent and owner sockets and starts the account service.
func openAccess(ctx context.Context, h *host, database *db.Store, cleanup *cleanups) (*accessMode, error) {
	cfg, logger := h.cfg, h.logger
	sharedRequested := cfg.MultiUser != nil && *cfg.MultiUser
	intent := cfg.MultiUser
	if sharedRequested {
		// Only the account service can opt in, along with the first setup grant.
		intent = nil
	}
	state, err := database.ConfigureAccess(ctx, intent)
	if err != nil {
		if errors.Is(err, db.ErrSharedAccessRequired) {
			return nil, config.Invalid(err)
		}
		return nil, err
	}
	a := &accessMode{state: state, publicURL: cfg.PublicURL, gate: newWorkGate()}
	origins := cfg.AllowedOrigins
	if sharedRequested || state.Mode != store.AccessPersonal {
		origin, err := sharedOrigin(cfg.PublicURL, h.listeners)
		if err != nil {
			return nil, config.Invalid(err)
		}
		origins = append(append([]string(nil), origins...), origin)
		a.publicURL = origin
		if err := a.openShared(ctx, h, database, cleanup); err != nil {
			return nil, err
		}
	}
	a.policy, err = guard.New(origins, logger)
	if err != nil {
		return nil, config.Invalid(err)
	}
	if w := cfg.WarnRemovedEnv(); w != "" {
		logger.Warn(w)
	}
	return a, nil
}

// openShared opens the private sockets and starts the account service on
// the canonical origin a.publicURL.
func (a *accessMode) openShared(ctx context.Context, h *host, database *db.Store, cleanup *cleanups) error {
	cfg, logger := h.cfg, h.logger
	agentSocket, err := config.AgentSocket(cfg.Getenv, cfg.DataDir)
	if err != nil {
		return config.Invalid(err)
	}
	agentAddr := listen.Addr{Network: "unix", Address: agentSocket, Private: true}
	op := startuptrace.Begin(ctx, "listeners", "open private agent listener", agentSocket)
	localAgent, err := agentAddr.Listen()
	op.End(err, "")
	if err != nil {
		return config.Invalid(fmt.Errorf("open private agent socket: %w", err))
	}
	cleanup.add(func() { _ = localAgent.Close() })
	svc := auth.New(database, a.publicURL, time.Now)
	control, err := ownercontrol.Open(cfg.DataDir, svc)
	if err != nil {
		return config.Invalid(fmt.Errorf("open private owner socket: %w", err))
	}
	cleanup.add(func() { _ = control.Close() })
	if err := control.DiscardBootstrap(); err != nil {
		return fmt.Errorf("clear private startup output: %w", err)
	}
	cleanup.add(func() { _ = control.DiscardBootstrap() })
	state, setup, err := svc.Start(ctx, cfg.MultiUser)
	if err != nil {
		return errors.New(auth.PublicMessage(err))
	}
	a.state, a.setup = state, setup
	a.control = control
	a.localAgent, a.agentURL = localAgent, agentAddr.URL()
	a.startAccess = svc.StartAccess
	a.api = api.NewAccess(svc, a.publicURL, state, func(at time.Time) {
		if err := control.DiscardBootstrap(); err != nil {
			logger.Warn("Could not remove private setup output. Remove owner/bootstrap.txt from the data directory.")
		}
		a.gate.open(at)
	})
	return nil
}
