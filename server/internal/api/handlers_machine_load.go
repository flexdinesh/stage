package api

import (
	"context"
	"net/http"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/machineload"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Machine load (docs/api/machines.md "Machine load", ADR 0038).

// RecordMachineLoad stores the load every worker heartbeat carries.
func RecordMachineLoad(hub *workerchan.Hub, load *machineload.Tracker) {
	hub.OnHeartbeat(func(id int64, beat workerchan.Heartbeat) { load.Record(id, beat.Load) })
}

// machineLoadJSON is a machine's load in /api/machines.
type machineLoadJSON struct {
	machineload.Load
	// ActiveRuns counts the runs Stage has on the machine now (launching,
	// running or needing input), for its owner and in personal mode only.
	ActiveRuns *int `json:"activeRuns,omitempty"`
}

// machineLevelJSON is the load of a machine seen only through grants on its
// connections: the verdict, no reading.
type machineLevelJSON struct {
	Level machineload.Level `json:"level"`
}

// ownerLoad adds whether m is busy and, for its owner, its run count and
// limit: they count work another caller may not see.
func (s *server) ownerLoad(ctx context.Context, m db.MachineInfo, out *machineInfoJSON, owner bool) error {
	busy, runs, err := s.machineBusy(ctx, m, out.Load.Load, owner)
	if err != nil {
		return err
	}
	if busy != "" {
		out.Busy = &busy
	}
	if owner {
		out.Load.ActiveRuns = &runs
	} else {
		out.RunLimit = nil
	}
	return nil
}

// machineLoad is GET /api/machines/{id}/load: the last hour, oldest first.
func (s *server) machineLoad(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"points": s.Load.History(id)})
	return nil
}

const (
	defaultLoadSpan = 24 * time.Hour
	defaultLoadStep = 30 // minutes
)

// machineLoadHistory is GET /api/machines/{id}/load/history: load in steps
// from a time until now.
func (s *server) machineLoadHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	now := time.Now().UTC()
	q := db.LoadQuery{Machine: id, From: now.Add(-defaultLoadSpan), Now: now, Pending: s.Load.Pending(id)}
	params := r.URL.Query()
	from, err := queryTime(params, "from", time.UTC)
	if err != nil {
		return err
	}
	if from != nil {
		q.From = *from
	}
	step, err := queryInt64(params, "step")
	if err != nil {
		return err
	}
	minutes := int64(defaultLoadStep)
	if step != nil {
		minutes = *step
	}
	if minutes < 1 || minutes > int64(db.LoadKeep/time.Minute) {
		return db.Invalid("invalid step %d (want minutes, 1 to %d)", minutes, int64(db.LoadKeep/time.Minute))
	}
	q.Step = time.Duration(minutes) * time.Minute
	buckets, err := s.Store.MachineLoadHistory(r.Context(), q)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"step": minutes, "buckets": buckets})
	return nil
}
