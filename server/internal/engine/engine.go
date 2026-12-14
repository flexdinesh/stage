// Package engine composes Stage's execution services.
package engine

import (
	"context"
	"log/slog"
	"sync"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/discovery"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/observe"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

type Engine struct {
	Connections *machine.Connections
	Coordinator *coordinator.Service
	Observe     *observe.Service
	Discovery   *discovery.Service
	// Teams is this server's Teams v1 selection (docs/adr/0033-teams-v1.md).
	// Later slices gate background work on it; it changes nothing yet.
	Teams rollout.Teams
}

type Options struct {
	Store     *db.Store
	Machines  *machine.Set
	Harnesses *harness.Registry
	Log       *slog.Logger
	// Teams is the server's immutable Teams v1 selection (zero: legacy).
	Teams rollout.Teams
}

func New(o Options) *Engine {
	conns := machine.NewConnections(o.Store, o.Machines, o.Harnesses)
	reader := discovery.NewReader(o.Store, conns)
	coord := coordinator.New(coordinator.Options{Store: o.Store, Connections: conns, Workspaces: reader, Log: o.Log, Teams: o.Teams})
	obs := observe.New(observe.Options{Store: o.Store, Adapters: conns, Coordinator: coord, Log: o.Log})
	disc := discovery.New(discovery.Options{Store: o.Store, Connections: conns, Reader: reader, Poller: coord, Log: o.Log})
	return &Engine{Connections: conns, Coordinator: coord, Observe: obs, Discovery: disc, Teams: o.Teams}
}

func NewForMachines(store *db.Store, reg *harness.Registry, set *machine.Set, log *slog.Logger) *Engine {
	return New(Options{Store: store, Machines: set, Harnesses: reg, Log: log})
}

// NewWithAdapters hosts adapters in process, each on its connection's
// machine (tests and fixed compositions).
func NewWithAdapters(store *db.Store, reg *harness.Registry, adapters map[int64]execution.Adapter, log *slog.Logger) *Engine {
	profile := harness.Profile{Kind: harness.ProfileServer, LocalProcesses: true}
	local := machine.NewLocal(db.LocalMachine, profile, nil)
	locals := map[int64]*machine.Local{local.ID(): local}
	var others []machine.Machine
	for id, a := range adapters {
		m := store.ConnectionMachine(id)
		if m == 0 {
			m = local.ID()
		}
		if locals[m] == nil {
			locals[m] = machine.NewLocal(m, profile, nil)
			others = append(others, locals[m])
		}
		locals[m].Install(id, id, a)
	}
	s := NewForMachines(store, reg, machine.MustSet(local, others...), log)
	for _, l := range locals {
		l.OnChange(s.ConnectionsChanged)
	}
	return s
}

func (e *Engine) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { e.Observe.Run(startuptrace.Without(ctx)) })
	e.Discovery.Run(ctx)
	wg.Wait()
}

func (e *Engine) Kick() {
	e.Discovery.Kick()
	e.Observe.Kick()
}

func (e *Engine) ConnectionsChanged(old, next int64) {
	e.Observe.ConnectionsChanged(old, next)
	e.Discovery.Kick()
}
