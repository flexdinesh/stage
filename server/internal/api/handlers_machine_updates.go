package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Worker updates (docs/adr/0015-worker-updates.md, docs/api.md "Machines").

// buildJSON is a machine's build.
type buildJSON struct {
	Identity string `json:"identity"`
	Version  string `json:"version"`
	Commit   string `json:"commit"`
	Channel  string `json:"channel"`
	// Mode is the worker installation's mode ("" unknown).
	Mode string `json:"mode"`
	// Updatable: the worker can update itself when asked; Reason says why
	// not.
	Updatable bool   `json:"updatable"`
	Reason    string `json:"reason,omitempty"`
}

// updateJSON is a remote machine's update state.
type updateJSON struct {
	// Policy is off, notify or auto.
	Policy string `json:"policy"`
	// Status is up_to_date, behind, ahead, diverged, unsupported or
	// unknown, against Target.
	Status string  `json:"status"`
	Target *string `json:"target"`
	Reason string  `json:"reason,omitempty"`
	// Last is the worker's latest update run (null: none reported).
	Last *workerchan.UpdateRecord `json:"last"`
	// Problem is what keeps a behind worker from Target (absent: nothing
	// known). Retry is Stage's next own try; without it the user has to act.
	Problem *workerchan.Blocker `json:"problem,omitempty"`
	Retry   *updates.Retry      `json:"retry,omitempty"`
}

// NewUpdates is the worker update service of a server running main (zero:
// this binary's build). gh nil: no GitHub reads; commits and releases
// compare only when equal. record notifies a machine's owner of an update
// that needs them (nil: nobody).
func NewUpdates(store *db.Store, hub *workerchan.Hub, main updates.Build, gh updates.GitHub, record workevent.Recorder, log *slog.Logger) *updates.Service {
	if main == (updates.Build{}) {
		main = updates.Build{Version: buildinfo.Version, Commit: buildinfo.Revision()}
	}
	return updates.New(updates.Options{
		Main:   main,
		GitHub: gh,
		Hub:    hub,
		Policy: func(ctx context.Context, id int64) (string, error) {
			m, err := store.GetMachineInfo(ctx, id)
			return m.UpdatePolicy, err
		},
		Alert: func(ctx context.Context, id int64, target string, why *workerchan.Blocker) error {
			// Read first: this runs on every report of a worker.
			if m, err := store.GetMachineInfo(ctx, id); err != nil || m.UpdateAlert == target {
				return err
			}
			return record.Write(ctx, store, func(tx *db.Store) ([]workevent.Notice, error) {
				told, err := tx.SetMachineUpdateAlert(ctx, id, target)
				if err != nil || !told || why == nil {
					return nil, err
				}
				return []workevent.Notice{{Update: &workevent.UpdateBlocked{MachineID: id, Summary: why.Summary}}}, nil
			})
		},
		Logger: log,
	})
}

// machineUpdate fills out's build and update for m.
func (s *server) machineUpdate(ctx context.Context, m db.MachineInfo, out *machineInfoJSON) {
	if out.Kind == "local" {
		main := s.Updates.Main()
		out.Build = &buildJSON{Identity: buildinfo.Identity, Version: main.Version, Commit: main.Commit, Channel: workerchan.ChannelOf(main.Version)}
		return
	}
	u := &updateJSON{Policy: m.UpdatePolicy, Status: updates.StatusUnknown}
	out.Update = u
	ready, _ := s.Channels.Advertisement(m.ID)
	if !out.Online || ready == nil {
		u.Reason = "The machine is offline."
		return
	}
	b := ready.Build
	a := s.Updates.Assess(ctx, b)
	u.Status, u.Reason = a.Status, a.Reason
	if a.Target != "" {
		u.Target = &a.Target
	}
	if b != nil {
		out.Build = &buildJSON{Identity: b.Identity, Version: b.Version, Commit: b.Commit, Channel: b.Channel, Mode: b.Mode, Updatable: b.Updatable, Reason: b.Reason}
		u.Last = s.Updates.LastUpdate(m.ID, b.LastUpdate)
		next := s.Updates.Outlook(m.ID, b, a, m.UpdatePolicy)
		u.Problem, u.Retry = next.Problem, next.Retry
	}
}

// updateMachine is POST /api/machines/{id}/update {to?, check?}: ask a
// remote machine's worker to install to (default its target: main's
// build). A dev target must be a commit of main, a stable one a published
// release; either may be older than the worker. 202 {target}.
func (s *server) updateMachine(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var body struct {
		To    string `json:"to"`
		Check bool   `json:"check"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	if id == s.Engine.Connections.Machines().DefaultID() {
		return &db.ConflictError{Code: "local_machine", Msg: "This computer runs the Stage server: it updates only when you update Stage here."}
	}
	ready, _ := s.Channels.Advertisement(id)
	if ready == nil {
		return &db.ConflictError{Code: "machine_offline", Msg: "The machine is offline: its worker is not connected."}
	}
	b := ready.Build
	if b == nil {
		return &db.ConflictError{Code: workerchan.CodeUpdateUnavailable, Msg: "This worker does not report its build: update Stage on it by hand once."}
	}
	if reason := b.MigrationReason(); reason != "" {
		return &db.ConflictError{Code: workerchan.CodeUpdateUnavailable, Msg: reason}
	}
	// A worker that reported it cannot update looks again when asked: the
	// user may just have fixed it.
	to := body.To
	if to == "" {
		a := s.Updates.Assess(r.Context(), b)
		if a.Target == "" {
			return &db.ConflictError{Code: "update_target_unknown", Msg: a.Reason}
		}
		to = a.Target
	} else if err := s.checkTarget(r.Context(), b.Channel, to); err != nil {
		return err
	}
	if err := s.Updates.Send(r.Context(), id, workerchan.UpdateRequest{To: to, Check: body.Check}); err != nil {
		return writeWorkerCallError(w, err)
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"target": to})
	return nil
}

// writeWorkerCallError answers a call to a worker that failed.
func writeWorkerCallError(w http.ResponseWriter, err error) error {
	var re *workerchan.RemoteError
	switch {
	case errors.Is(err, workerchan.ErrOffline):
		return &db.ConflictError{Code: "machine_offline", Msg: "The machine is offline: its worker is not connected."}
	case errors.Is(err, workerchan.ErrNegotiating):
		return &db.ConflictError{Code: "machine_setup_starting", Msg: err.Error()}
	case errors.Is(err, workerchan.ErrLostReply):
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": err.Error(), "code": "lost_reply"})
		return nil
	case errors.As(err, &re):
		switch re.Code {
		case workerchan.CodeOperationUnavailable, workerchan.CodeUpdateUnavailable, workerchan.CodeUpdateRunning, workerchan.CodeSkillUnmanaged, workerchan.CodeAgentNotFound:
			return &db.ConflictError{Code: re.Code, Msg: re.Message}
		case workerchan.CodeInvalidTarget:
			return db.Invalid("%s", re.Message)
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": re.Error(), "code": re.Code})
		return nil
	}
	return err
}

// checkTarget validates a manual target for a worker on channel.
func (s *server) checkTarget(ctx context.Context, channel, to string) error {
	if !workerchan.ValidTarget(channel, to) {
		if channel == workerchan.ChannelDev {
			return db.Invalid("A Stage Dev worker takes a full 40-hex commit of main.")
		}
		return db.Invalid("A stable worker takes a release version (X.Y.Z).")
	}
	var ok bool
	var err error
	if channel == workerchan.ChannelDev {
		ok, err = s.Updates.OnMain(ctx, to)
	} else {
		ok, err = s.Updates.IsRelease(ctx, to)
	}
	switch {
	case err != nil:
		return &db.ConflictError{Code: "github_unavailable", Msg: "Could not check the target on GitHub: " + err.Error()}
	case !ok && channel == workerchan.ChannelDev:
		return db.Invalid("%s is not a commit of main.", to)
	case !ok:
		return db.Invalid("%s is not a published stable release.", to)
	}
	return nil
}
