package serve

import (
	"context"
	"log/slog"

	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/instance"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

// host is this process holding the data dir with every listener open.
type host struct {
	cfg       config.Config // data dir canonical, sockets resolved
	logger    *slog.Logger
	listeners []*listen.Listener
	addrs     []listen.Addr // resolved, one per listener
	meta      instance.Meta
}

// openHost locks the data dir, opens every listener and records the holder.
// The database is not touched yet.
func openHost(ctx context.Context, o Options, cleanup *cleanups) (*host, error) {
	cfg := o.Config
	logger := o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	owner, err := instance.LockContext(ctx, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	cleanup.add(owner.Release)
	if o.OnLocked != nil {
		l, err := o.OnLocked()
		if err != nil {
			return nil, err
		}
		if l != nil {
			logger = l
		}
	}
	cfg.DataDir = owner.DataDir
	op := startuptrace.Begin(ctx, "listeners", "resolve socket paths for data directory", cfg.DataDir)
	err = cfg.ResolveSockets()
	op.End(err, "")
	if err != nil {
		return nil, config.Invalid(err)
	}
	lns, err := listen.OpenAllContext(ctx, cfg.Listen)
	if err != nil {
		return nil, err
	}
	cleanup.add(func() {
		for _, l := range lns {
			_ = l.Close()
		}
	})
	meta := instance.NewMeta()
	if o.Service != nil {
		meta.Managed, meta.Manager, meta.Service = true, o.Service.Manager, o.Service.Name
	}
	addrs := make([]listen.Addr, len(lns))
	for i, l := range lns {
		addrs[i] = l.Spec
		meta.Listeners = append(meta.Listeners, l.Spec.URL())
	}
	if err := owner.Record(meta); err != nil {
		return nil, err
	}
	return &host{cfg: cfg, logger: logger, listeners: lns, addrs: addrs, meta: meta}, nil
}

// storage is the owned, migrated database.
type storage struct {
	db    *db.Store
	lease store.Lease
}

// openStorage opens the engine, takes its ownership lease and migrates.
func openStorage(ctx context.Context, h *host, cleanup *cleanups) (*storage, error) {
	pool, err := openEngine(ctx, h.cfg, h.meta.InstanceID, h.logger)
	if err != nil {
		return nil, err
	}
	cleanup.add(func() { _ = pool.Close() })
	lease, err := acquireOwnership(ctx, h.cfg, pool)
	if err != nil {
		return nil, err
	}
	cleanup.add(func() { _ = lease.Release() })
	op := startuptrace.Begin(ctx, "storage", "migrate database", "")
	err = migrate(ctx, pool, h.logger)
	op.End(err, "")
	if err != nil {
		return nil, err
	}
	return &storage{db: db.NewStore(pool), lease: lease}, nil
}
