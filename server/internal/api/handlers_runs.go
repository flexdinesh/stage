package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Owner run control (ADR 0033 "Revocation", docs/api.md "Machine runs",
// #900). On a shared server a registration's owner, in
// person or through their agent credential, lists the active runs on their
// machine and stops any of them by its opaque handle. Runs the owner
// cannot see carry no task, title, prompt, session or link; stopping one
// reads nothing of it.

// errRunUnavailable answers a handle that names no run on the machine.
var errRunUnavailable = &db.UnavailableError{Code: "run_unavailable", Msg: "This run is not available."}

type runTaskJSON struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type runInitiatorJSON struct {
	UserID      int64  `json:"userId"`
	DisplayName string `json:"displayName"`
}

// machineRunJSON is one active run as its machine's owner sees it.
type machineRunJSON struct {
	Handle       string            `json:"handle"`
	ConnectionID int64             `json:"connectionId"`
	State        db.TaskState      `json:"state"`
	StartedAt    *time.Time        `json:"startedAt"`
	Stop         *stopJSON         `json:"stop"`
	Task         *runTaskJSON      `json:"task,omitempty"`
	Initiator    *runInitiatorJSON `json:"initiator,omitempty"`
}

// runStop is a stop request's state in a response, nil when none.
func runStop(st db.AttemptStop) *stopJSON {
	if st.Disposition != db.DispositionStop {
		return nil
	}
	v := stopView(st)
	return &v
}

// machineOwner checks the request's caller owns the {id} machine's
// registration: 404 when the machine is not visible (and in personal
// mode, which has no owner routes), 403 resource_forbidden
// when it is visible but someone else's. A worker-gateway machine agent is
// never an owner. It returns the machine and the owner's account.
func (s *server) machineOwner(r *http.Request) (int64, int64, error) {
	ctx := r.Context()
	v, err := s.resourceView(ctx)
	if err != nil {
		return 0, 0, err
	}
	id, err := pathID(r)
	if err != nil {
		return 0, 0, err
	}
	if !v.enforced {
		return 0, 0, fmt.Errorf("%w: machine %d not found", db.ErrNotFound, id)
	}
	if v.machineAgent() {
		return 0, 0, resourceForbidden()
	}
	if !v.machineVisible(id) {
		return 0, 0, fmt.Errorf("%w: machine %d not found", db.ErrNotFound, id)
	}
	c, _ := credentialFrom(ctx)
	account := c.identity.Account.ID
	if account <= 0 || v.inv.Machines[id].Owner.UserID != account {
		return 0, 0, resourceForbidden()
	}
	return id, account, nil
}

// listMachineRuns is GET /api/machines/{id}/runs: the machine's active
// runs, with the task and initiator only where the owner sees the work.
func (s *server) listMachineRuns(w http.ResponseWriter, r *http.Request) error {
	machine, _, err := s.machineOwner(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	runs, err := s.Store.MachineRuns(ctx, machine)
	if err != nil {
		return err
	}
	names, err := s.displayNames(ctx, runs)
	if err != nil {
		return err
	}
	out := make([]machineRunJSON, 0, len(runs))
	for _, run := range runs {
		m := machineRunJSON{Handle: run.Handle, ConnectionID: run.ConnectionID, State: run.State, StartedAt: run.StartedAt, Stop: runStop(run.Stop)}
		if run.Visible {
			m.Task = &runTaskJSON{ID: run.TaskID, Title: run.Title}
			if run.InitiatorID != nil {
				m.Initiator = &runInitiatorJSON{UserID: *run.InitiatorID, DisplayName: names[*run.InitiatorID]}
			}
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": out})
	return nil
}

// displayNames are the visible runs' initiators' display names (empty for
// an account that no longer exists).
func (s *server) displayNames(ctx context.Context, runs []db.MachineRun) (map[int64]string, error) {
	out := map[int64]string{}
	err := s.Store.ReadAccess(ctx, func(r store.Access) error {
		for _, run := range runs {
			if !run.Visible || run.InitiatorID == nil {
				continue
			}
			if _, done := out[*run.InitiatorID]; done {
				continue
			}
			a, err := r.Account(ctx, *run.InitiatorID)
			if errors.Is(err, store.ErrNotFound) {
				out[*run.InitiatorID] = ""
				continue
			}
			if err != nil {
				return err
			}
			out[*run.InitiatorID] = a.DisplayName
		}
		return nil
	})
	return out, err
}

// stopMachineRun is POST /api/machines/{id}/runs/{handle}/stop: the owner
// stops a run on their machine by handle. 202 while the stop is pending or
// acknowledged, 200 once the run stopped; a repeat returns the current
// state without dispatching again.
func (s *server) stopMachineRun(w http.ResponseWriter, r *http.Request) error {
	machine, account, err := s.machineOwner(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	handle := r.PathValue("handle")
	if handle == "" {
		return errRunUnavailable
	}
	run, err := s.Store.RunByHandle(ctx, handle)
	if errors.Is(err, db.ErrNotFound) {
		return errRunUnavailable
	}
	if err != nil {
		return err
	}
	// The handle must name a run on this machine: its attempt's pinned
	// destination. The run's work is read without the owner's viewer and
	// never disclosed.
	internal := db.WithoutWorkViewer(ctx)
	d, err := s.Store.LaunchDestination(internal, run.TaskID, run.Attempt)
	if errors.Is(err, db.ErrNotFound) {
		return errRunUnavailable
	}
	if err != nil {
		return err
	}
	conn, err := s.Store.GetHarnessConnection(internal, d.ConnectionID)
	if errors.Is(err, db.ErrNotFound) || err == nil && conn.MachineID != machine {
		return errRunUnavailable
	}
	if err != nil {
		return err
	}
	res, err := s.Engine.Coordinator.RequestStop(ctx, run.TaskID, run.Attempt, &account)
	if err == nil {
		// The owner stopped it: a pause no longer lets the run continue.
		if err := s.Store.CancelPause(internal, run.TaskID); err != nil {
			return err
		}
	}
	body := map[string]any{"handle": handle, "stop": runStop(res.Stop)}
	var conflict *db.ConflictError
	switch {
	case err == nil:
	case errors.Is(err, db.ErrSessionUnavailable):
		return errRunUnavailable
	case errors.Is(err, coordinator.ErrStopFailed):
		body["error"], body["code"] = coordinator.ErrStopFailed.Error(), "stop_failed"
		writeJSON(w, http.StatusBadGateway, body)
		return nil
	case errors.As(err, &conflict) && conflict.Code != "":
		body["error"], body["code"] = conflict.Msg, conflict.Code
		writeJSON(w, http.StatusConflict, body)
		return nil
	default:
		return err
	}
	status := http.StatusAccepted
	if res.Stop.State == db.StopStopped {
		status = http.StatusOK
	}
	writeJSON(w, status, body)
	return nil
}
