package serve

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/distro"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/formfactor"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/harnesses"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/instructions"
	"github.com/flexdinesh/stage/server/internal/jobs"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/consumer"
	"github.com/flexdinesh/stage/server/internal/machine/storeports"
	"github.com/flexdinesh/stage/server/internal/machineload"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/release"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/schedule"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/skills"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
	"github.com/flexdinesh/stage/server/internal/toolpath"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// workRuntime is the one background runtime behind every listener: the
// machines, the engine over them, and the loops that act on its work.
type workRuntime struct {
	secrets  *secretuse.Service
	elevated *elevated.Service
	store    *db.Store
	logger   *slog.Logger
	cliName  string // the CLI agent instructions name
	registry *harness.Registry
	skill    *agentskill.Manager // the Stage skill of this machine's agents
	packages *packages.Machine   // what this machine offers to install
	// agentFiles has this machine's shared instructions and skills, which
	// instructions and skills bring to every machine.
	agentFiles   *agentfiles.Manager
	instructions *instructions.Service
	skills       *skills.Service

	local    *localMachine
	machines *machine.Set // local, plus one per joined worker
	channels *workerchan.Hub
	load     *machineload.Tracker // every machine's load
	hosts    *remote.Hosts

	eng      *engine.Engine
	notifier *notify.Notifier
	inbox    *notify.Hub
	jobs     *jobs.Runner // Web Push delivery

	releases  *perConnection[*release.Runner]
	ready     *release.Runner
	schedules *perConnection[*schedule.Runner]
	moved     *movedRetirer

	startAccess db.StartAccess
	// scheduleSince is the claim time. startWork sets it before schedules
	// runs, and only a running schedules builds runners from it.
	scheduleSince time.Time

	loops sync.WaitGroup // background loops, ended by the server's ctx
}

// startRuntime builds the runtime and starts its background work, which
// waits at the access mode's gate. stop cancels ctx.
func startRuntime(ctx context.Context, stop context.CancelFunc, o Options, h *host, a *accessMode, store *db.Store, cleanup *cleanups) (*workRuntime, error) {
	rt := composeRuntime(ctx, o, h, a, store)
	cleanup.add(func() {
		stop()
		rt.loops.Wait() // background loops exit once ctx ends
		rt.local.close()
	})
	provider := o.SecretTarget
	if raw := h.cfg.Getenv(config.SecretConsumerEnv); raw != "" && provider == nil {
		var err error
		provider, err = consumer.New(rt.local.Local, a.api != nil, raw)
		if err != nil {
			h.logger.Warn("one-time input disabled", "reason", err)
		}
	}
	// Personal access has no authentication. A public bind or group socket
	// would give other accounts the same control as the local operator.
	if a.api == nil {
		for _, l := range h.listeners {
			addr, tcp := l.Addr().(*net.TCPAddr)
			if provider != nil && !l.Spec.Private && (!tcp || !addr.IP.IsLoopback()) {
				h.logger.Warn("one-time input disabled: personal access requires private Unix or loopback listeners")
				provider = nil
			}
		}
	}
	secrets, err := secretuse.NewService(ctx, store, a.startAccess, provider, rt.eng.Connections.ProposalSession)
	if err != nil {
		return nil, err
	}
	if raw := h.cfg.Getenv(config.SecretVaultEnv); raw != "" && provider != nil {
		closeVault, err := secrets.EnableVault(h.cfg.DataDir, raw)
		if err != nil {
			h.logger.Warn("saved input disabled: check vault configuration, permissions and current key")
		} else {
			cleanup.add(closeVault)
		}
	}
	rt.secrets = secrets
	secrets.Notify = rt.notifier.Review
	rt.notifier.ReviewID = secrets.ReviewID
	rt.composeElevated(h.cfg.Getenv)
	rt.wireHooks()
	if err := rt.local.compose(ctx, store, h.cfg, rt.registry, rt.moved.heldElsewhere, o.HarnessOverrides, rt.eng.Kick, rt.cliName, h.logger); err != nil {
		return nil, err
	}
	rt.serveWorkers(ctx, a.api, o.SkillSource)
	if raw := h.cfg.Getenv(config.WorkerConsumerEnv); raw != "" {
		if a.api == nil || secrets.EnableWorker(rt.channels, a.publicURL, raw) != nil {
			h.logger.Warn("worker input disabled: check shared HTTPS and worker consumer policy")
		}
	}
	rt.loops.Go(func() { rt.skill.Watch(ctx, time.Minute) })
	rt.loops.Go(func() { sampleLocalMachine(ctx, rt.load, h.cfg.DataDir) })
	rt.loops.Go(func() { storeMachineLoad(startuptrace.Without(ctx), rt.load, store, h.logger) })
	if err := rt.joinRemotes(ctx); err != nil {
		return nil, err
	}
	rt.startWork(ctx, a)
	return rt, nil
}

// composeRuntime names the local machine and builds the engine, notifier and
// runners over it. Nothing runs yet.
func composeRuntime(ctx context.Context, o Options, h *host, a *accessMode, store *db.Store) *workRuntime {
	cfg, logger := h.cfg, h.logger
	// Agent instructions name the CLI this identity installed on PATH.
	home, _ := os.UserHomeDir()
	rt := &workRuntime{
		store: store, logger: logger, startAccess: a.startAccess,
		cliName: install.CLIName(home, buildinfo.Identity),
		// The fixed harness composition: every kind this server knows, in order.
		registry: harnesses.Registry(),
	}
	tools := &toolpath.Resolver{Getenv: cfg.Getenv}
	rt.packages = &packages.Machine{Packages: harnesses.Packages(), Tools: tools}
	exe, _ := os.Executable()
	onPath := func(command string) bool {
		_, err := tools.LookPath(command)
		return err == nil
	}
	rt.skill = install.Skill(install.Deps{Platform: install.Platform{Home: home}, Identity: buildinfo.Identity}, exe, onPath)
	rt.agentFiles = agentfiles.New(home, cfg.DataDir, cfg.Getenv, onPath)
	profile := o.Profile
	if profile.Kind == "" {
		profile.Kind = harness.ProfileServer
	}
	describeLocalMachine(ctx, store, profile, cfg.PublicURL, logger)
	// The machine-runtime seam: the in-process local machine, plus a remote
	// machine per joined worker (serveWorkers, ADR 0002).
	rt.local = &localMachine{Local: machine.NewLocal(db.LocalMachine, profile, machine.LocalOps{})}
	rt.machines = machine.MustSet(rt.local)

	eng := engine.New(engine.Options{Store: store, Machines: rt.machines, Harnesses: rt.registry, Log: logger})
	eng.Coordinator.PublicURL = cfg.PublicURL
	eng.Coordinator.SharedAccess = a.api != nil
	eng.Coordinator.LocalAgentURL = a.agentURL
	eng.Coordinator.CLI = rt.cliName
	eng.Coordinator.ClaimStaleAfter = cfg.ClaimStaleAfter
	eng.Coordinator.StartAccess = a.startAccess
	rt.eng = eng

	rt.notifier = notify.New(store, cfg.PublicURL, logger)
	rt.notifier.SharedAccess = a.api != nil
	// One inbox hub wakes notification streams on inserts (notifier), reads
	// (API), prunes and task transitions (badge). Streams end with ctx.
	rt.inbox = notify.NewHub(ctx)
	rt.notifier.Inbox = rt.inbox
	rt.jobs = jobs.NewRunner(store, logger, slices.Concat(rt.notifier.Handlers(), eng.Coordinator.Handlers())...)
	rt.jobs.Machines = func() []int64 {
		var ids []int64
		for _, m := range rt.machines.All() {
			if m.Online() {
				ids = append(ids, m.ID())
			}
		}
		return ids
	}
	rt.notifier.Kick = rt.jobs.Kick

	// One release and one Stage schedule runner per active connection, on
	// every machine; the sets follow instance switches. Ready marking runs once,
	// with or without connections (a member with no harness reads ready).
	rt.releases = newPerConnection(store, rt.newReleaseRunner)
	rt.ready = release.NewReadyRunner(store, logger)
	rt.schedules = newPerConnection(store, rt.newScheduleRunner)
	// Retires connections whose instance moved to another machine (moved.go).
	rt.moved = newMovedRetirer(store, eng.Discovery.FullSyncEvery, logger)
	rt.moved.connectors = rt.connectors
	rt.moved.reachable = func(id int64) bool {
		m, ok := rt.machines.Get(id)
		return ok && m.Online()
	}
	rt.moved.onRetired = func(id, old, next int64) {
		if m, ok := rt.machines.Get(id); ok {
			m.Retired(old)
		}
		eng.ConnectionsChanged(old, next)
	}
	return rt
}

// describeLocalMachine records the local machine's default name and what it
// runs on. Failures only log.
func describeLocalMachine(ctx context.Context, store *db.Store, profile harness.Profile, publicURL string, logger *slog.Logger) {
	nameLocalMachine(ctx, store, profile, publicURL, logger)
	if _, err := store.SetMachineOS(ctx, db.LocalMachine, workerchan.HostOS(runtime.GOOS)); err != nil {
		logger.Warn("local machine os", "err", err)
	}
	if f := formfactor.Host(); f != "" {
		if _, err := store.SetMachineFormFactor(ctx, db.LocalMachine, f); err != nil {
			logger.Warn("local machine form factor", "err", err)
		}
	}
	if d := distro.Host(); d != "" {
		if _, err := store.SetMachineDistro(ctx, db.LocalMachine, d); err != nil {
			logger.Warn("local machine distro", "err", err)
		}
	}
}

func (rt *workRuntime) newReleaseRunner(connection int64) *release.Runner {
	r := release.NewRunner(rt.store, rt.eng.Coordinator, rt.logger)
	r.ConnectionID = connection
	r.Ready = false
	return r
}

func (rt *workRuntime) newScheduleRunner(connection int64) *schedule.Runner {
	sc := schedule.NewRunner(rt.store, rt.eng.Coordinator, rt.logger)
	sc.ConnectionID = connection
	sc.Since = rt.scheduleSince
	sc.Recorder = rt.notifier.Record
	// Unattended fires run under their authorizer (#899).
	sc.StartAccess = rt.startAccess
	return sc
}

// newAgentScheduleRunner fires every schedule run by agent. They need no
// connection, and it launches nothing (ADR 0024).
func (rt *workRuntime) newAgentScheduleRunner() *schedule.Runner {
	sc := schedule.NewRunner(rt.store, nil, rt.logger)
	sc.RunBy = db.RunByAgent
	sc.Since = rt.scheduleSince
	sc.Recorder = rt.notifier.Record
	sc.StartAccess = rt.startAccess
	return sc
}

// connectors are the live connectors of every machine.
func (rt *workRuntime) connectors() harness.Connectors {
	c, err := rt.machines.Connectors(rt.registry)
	if err != nil {
		rt.logger.Error("connectors", "err", err)
	}
	return c
}

// serveWorkers opens the worker channels and hosts remote machines over them.
func (rt *workRuntime) serveWorkers(ctx context.Context, access *api.Access, github http.RoundTripper) {
	store, logger := rt.store, rt.logger
	// Worker channels end with ctx, so Shutdown does not wait on their
	// streams (docs/runtime.md "Worker channel").
	channels := workerchan.NewHub(ctx, workerchan.Options{
		Version: buildinfo.Version,
		Seen: api.TouchMachineFunc(store, func(err error) {
			logger.Warn("machine presence", "err", err)
		}),
		AllowUpcall: func(kind string) bool {
			if !access.Pending() {
				return true
			}
			switch kind {
			case remote.KindSetupSnapshot, remote.KindSettingsGet, remote.KindStatusError,
				remote.KindIdentityActive, remote.KindIdentityActiveIdentity, remote.KindIdentitySet, remote.KindIdentitySwitch:
				// Existing workers can reconcile their own harness
				// identities so they can advertise a ready snapshot.
				return true
			default:
				return false
			}
		},
	})
	rt.channels = channels
	rt.instructions = instructions.New(store, channels, rt.agentFiles, logger)
	rt.skills = skills.New(store, channels, rt.agentFiles.Skills, github, logger)
	api.RecordMachineHost(channels, store, func(err error) {
		logger.Warn("machine os and form factor", "err", err)
	})
	// Jobs that waited for the machine start now (ADR 0041).
	channels.OnReady(func(int64) { rt.jobs.Kick() })
	rt.load = machineload.NewTracker(nil)
	api.RecordMachineLoad(channels, rt.load)
	channels.SetConnectionOwner(store.ConnectionMachine)
	rt.eng.ServeWorkers(channels)
	// Remote machines: each joined machine's connections are proxied over
	// its worker channel (ADR 0002, docs/execution.md "Remote machines").
	rt.hosts = remote.NewHosts(rt.machines, channels, func(machineID int64) []int64 {
		var ids []int64
		for _, c := range store.ActiveConnections() {
			if c.Machine == machineID {
				ids = append(ids, c.ID)
			}
		}
		return ids
	}, func() {
		rt.eng.Kick()
		rt.resyncRunners()
	}, logger)
	// Remote connection setup: each worker runs its machine's connectors;
	// the main server proxies them and answers their setup ports from its
	// record (never storing harness credentials).
	rt.hosts.SetSetup(remoteSetupHooks(store, rt.registry, rt.eng.Kick))
	storeports.ServeSetup(channels, func(machineID int64) storeports.Ports {
		p := storeports.New(store.OnMachine(machineID), rt.registry)
		p.Held = rt.moved.heldElsewhere
		return p
	}, rt.workerSwitched, harnesses.Modules())
}

// joinRemotes hosts every joined machine and checks that the connectors of
// all machines compose.
func (rt *workRuntime) joinRemotes(ctx context.Context) error {
	remotes, err := rt.store.ListMachines(ctx)
	if err != nil {
		return err
	}
	for _, m := range remotes {
		if m.ID != rt.machines.DefaultID() {
			rt.hosts.Join(m.ID)
		}
	}
	_, err = rt.machines.Connectors(rt.registry)
	return err
}

// startWork opens the gate, unless a pending claim still holds it, and
// starts the background loops once it opens. Loops act as the system. Only
// the engine's first discovery stays in the startup trace.
func (rt *workRuntime) startWork(ctx context.Context, a *accessMode) {
	system := principal.Actor{Kind: principal.System}
	systemCtx := principal.With(startuptrace.Without(ctx), system)
	a.gate.recoverLaunching = func() { rt.eng.Coordinator.RecoverLaunching(systemCtx) }
	if !a.api.Pending() {
		var at time.Time
		if a.state.ClaimedAt != nil {
			at = *a.state.ClaimedAt
		}
		a.gate.open(at)
	}
	// Launches dispatched for a request that has answered: on shutdown the
	// ones in flight end and the rest wait for the next server's recovery.
	rt.loops.Go(func() {
		<-systemCtx.Done()
		rt.eng.Coordinator.StopDispatches()
	})
	rt.loops.Go(func() {
		select {
		case <-systemCtx.Done():
			return
		case rt.scheduleSince = <-a.gate.opened:
		}
		if err := rt.elevated.Start(systemCtx); err != nil {
			rt.logger.Error("elevated commands", "err", err)
		}
		rt.loops.Go(rt.elevated.Wait)
		rt.loops.Go(func() { rt.jobs.Run(systemCtx) })
		rt.loops.Go(func() { pruneNotifications(systemCtx, rt.store, rt.logger, rt.inbox.Signal) })
		rt.loops.Go(func() { rt.eng.Run(principal.With(ctx, system)) })
		rt.loops.Go(func() { rt.releases.Run(systemCtx) })
		rt.loops.Go(func() { rt.ready.Run(systemCtx) })
		rt.loops.Go(func() { rt.schedules.Run(systemCtx) })
		agentSchedules := rt.newAgentScheduleRunner()
		rt.loops.Go(func() { agentSchedules.Run(systemCtx) })
		rt.loops.Go(func() { rt.moved.Run(systemCtx) })
		rt.loops.Go(func() { rt.instructions.Watch(systemCtx, time.Minute) })
		rt.loops.Go(func() { rt.skills.Watch(systemCtx, time.Minute) })
		rt.loops.Go(func() { sweepStagedAttachments(systemCtx, rt.store, rt.logger) })
	})
}
