package serve

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/machineload"
)

// sampleLocalMachine records this machine's own load until ctx ends, as a
// worker's heartbeat does for its machine (ADR 0038).
func sampleLocalMachine(ctx context.Context, load *machineload.Tracker, dataDir string) {
	home, _ := os.UserHomeDir()
	s := machineload.NewSampler(home, dataDir)
	t := time.NewTicker(machineload.Interval)
	defer t.Stop()
	for {
		load.Record(db.LocalMachine, s.Sample())
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

const (
	// loadStoreEvery is how often load history is stored; a crash loses at
	// most this much of it.
	loadStoreEvery = 5 * time.Minute
	// loadLastStore bounds the store at shutdown.
	loadLastStore = 5 * time.Second
)

// storeMachineLoad stores every machine's load by the minute until ctx ends,
// then once more, so a restart keeps the history.
func storeMachineLoad(ctx context.Context, load *machineload.Tracker, store *db.Store, log *slog.Logger) {
	save := func(ctx context.Context) {
		minutes := load.Drain()
		if len(minutes) == 0 {
			return
		}
		if err := store.AddMachineLoad(ctx, minutes); err != nil {
			load.Restore(minutes)
			log.Warn("store machine load", "err", err)
		}
	}
	t := time.NewTicker(loadStoreEvery)
	defer t.Stop()
	var pruned time.Time
	for {
		if now := time.Now(); now.Sub(pruned) >= time.Hour {
			pruned = now
			if err := store.PruneMachineLoad(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				log.Warn("prune machine load", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), loadLastStore)
			defer cancel()
			save(last)
			return
		case <-t.C:
			save(ctx)
		}
	}
}
