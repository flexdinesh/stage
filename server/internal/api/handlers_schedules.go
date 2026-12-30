package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/cronexpr"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// scheduleRunsLimit: runs returned on a schedule detail read.
const scheduleRunsLimit = 50

type scheduleRunJSON struct {
	db.ScheduleRun
	Task *taskJSON `json:"task"`
}

type scheduleDetailJSON struct {
	db.Schedule
	Runs []scheduleRunJSON `json:"runs"`
}

func (s *server) scheduleJSON(sc db.Schedule) db.Schedule {
	sc.ExecutionConfig = configForClient(sc.ExecutionConfig)
	if sc.WorkspacePin != nil {
		sc.WorkspaceID = db.WorkspaceID(sc.Connection(), sc.WorkspacePin.ExternalID, sc.WorkspacePin.Root)
	}
	return sc
}

// linkedSchedule is one schedule with its Stage link.
func (s *server) linkedSchedule(ctx context.Context, sc db.Schedule) db.Schedule {
	sc = s.scheduleJSON(sc)
	sc.StageLink = s.stageLink(ctx, "/schedules/", sc.ID)
	return sc
}

func (s *server) listSchedules(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	project, err := s.projectFilter(r, "project")
	if err != nil {
		return err
	}
	f := db.ScheduleFilter{ProjectID: project}
	if v := strings.TrimSpace(q.Get("dueWithin")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			return db.Invalid("invalid dueWithin %q (want a duration, e.g. 24h)", v)
		}
		before := time.Now().Add(d)
		f.DueBefore = &before
	}
	out, err := s.Store.ListSchedules(r.Context(), f)
	if err != nil {
		return err
	}
	for i := range out {
		out[i] = s.scheduleJSON(out[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": out})
	return nil
}

type createScheduleReq struct {
	taskConfigReq
	Notes  string `json:"notes"`
	Cron   string `json:"cron"`
	Tz     string `json:"tz"`
	Paused bool   `json:"paused"`
}

// validCron checks cron in zone tz (400 with the parse error).
func validCron(cron, tz string) error {
	if _, err := cronexpr.Parse(cron, tz); err != nil {
		return db.Invalid("%s", err.Error())
	}
	return nil
}

func (s *server) createSchedule(w http.ResponseWriter, r *http.Request) error {
	var req createScheduleReq
	if err := decodeConfig(r, &req, true); err != nil {
		return err
	}
	visibility, err := s.visibilityField(req.Visibility)
	if err != nil {
		return err
	}
	if req.TreeID != nil || req.Needs != nil || req.Review != nil || req.Start {
		return db.Invalid("treeId, needs, review and start are not schedule fields")
	}
	if req.AutoMachine {
		return db.Invalid("a schedule runs on one connection and workspace: autoMachine is a task field")
	}
	runBy := db.RunByStage
	if req.RunBy != nil {
		if !req.RunBy.Valid() {
			return db.Invalid("invalid runBy %q (want stage|agent)", *req.RunBy)
		}
		runBy = *req.RunBy
	}
	// A schedule names a connection and a workspace, or neither: run by agent
	// (ADR 0024), or paused while run by Stage (a draft, ADR 0019).
	if req.WorkspaceID.V == "" && (req.ConnectionID != nil || !req.Paused && runBy == db.RunByStage) {
		return db.DestinationRequired()
	}
	if err := s.chooseConnection(r, &req.taskConfigReq); err != nil {
		return err
	}
	in, err := req.validate()
	if err != nil {
		return err
	}
	if err := s.resolveNewTaskDefaults(r.Context(), &in); err != nil {
		return err
	}
	if err := s.validateTaskDestination(r.Context(), in); err != nil {
		return err
	}
	if err := validCron(req.Cron, req.Tz); err != nil {
		return err
	}
	sc, err := s.Store.CreateSchedule(r.Context(), db.NewSchedule{Visibility: visibility,
		ExecutionConfig: in.ExecutionConfig, DefaultsResolved: in.DefaultsResolved, ConnectionID: in.ConnectionID,
		ProjectID: in.ProjectID, WorkspaceID: in.WorkspaceID, Title: in.Title, Prompt: in.Prompt,
		Notes: req.Notes, AttachmentIDs: in.AttachmentIDs,
		Cron: req.Cron, Tz: req.Tz, Paused: req.Paused, RunBy: runBy, OriginSession: in.OriginSession,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, s.linkedSchedule(r.Context(), sc))
	return nil
}

func (s *server) getSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sc, err := s.Store.GetSchedule(ctx, id)
	if err != nil {
		return err
	}
	runs, err := s.Store.ScheduleRuns(ctx, id, scheduleRunsLimit)
	if err != nil {
		return err
	}
	out := scheduleDetailJSON{Schedule: s.linkedSchedule(ctx, sc), Runs: make([]scheduleRunJSON, len(runs))}
	for i, run := range runs {
		out.Runs[i] = scheduleRunJSON{ScheduleRun: run}
		if run.Task != nil {
			tj := s.task(r.Context(), *run.Task)
			out.Runs[i].Task = &tj
		}
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) updateSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.SchedulePatch
	if err := decodeConfig(r, &p, false); err != nil {
		return err
	}
	if p.WorkspaceID.Null && !p.ConnectionID.Null {
		return db.DestinationRequired()
	}
	current, err := s.Store.GetSchedule(r.Context(), id)
	if err != nil {
		return err
	}
	p.Validated = true
	p.ValidatedConnection, p.ValidatedProject, p.ValidatedBinding = current.Connection(), current.ProjectID, current.BindingID
	p.ValidatedWorkspace = current.WorkspacePin
	if err := validateConfigPatch(configPatch{
		ProjectID: &p.ProjectID, Title: &p.Title, Prompt: &p.Prompt,
		AttachmentIDs: &p.AttachmentIDs,
	}); err != nil {
		return err
	}
	original := taskDestination{current.Connection(), current.WorkspaceID}
	if err := s.validateDestinationPatch(r.Context(), original, p.ConnectionID, &p.ProjectID, p.WorkspaceID,
		current.ExecutionConfig, p.ExecutionConfig, current.Attachments, p.AttachmentIDs); err != nil {
		return err
	}
	if p.Notes.Set && p.Notes.Null {
		p.Notes.V, p.Notes.Null = "", false
	}
	for name, o := range map[string]db.Optional[string]{"cron": p.Cron, "tz": p.Tz} {
		if o.Set && o.Null {
			return db.Invalid("%s must not be null", name)
		}
	}
	if p.Paused.Set && p.Paused.Null {
		return db.Invalid("paused must not be null")
	}
	sc, err := s.Store.UpdateSchedule(r.Context(), id, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.linkedSchedule(r.Context(), sc))
	return nil
}

func (s *server) deleteSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteSchedule(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// runSchedule is Run now: spawn a task and start it (launch errors land on
// the task); run by agent, spawn it for an agent and notify it ready.
func (s *server) runSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var record workevent.Recorder
	if s.Push != nil {
		record = s.Push.Record
	}
	var task db.Task
	err = record.Write(ctx, s.Store, func(tx *db.Store) ([]workevent.Notice, error) {
		var err error
		if task, err = tx.RunScheduleNow(ctx, id); err != nil || task.RunBy != db.RunByAgent {
			return nil, err
		}
		return []workevent.Notice{{Ready: task.ID}}, nil
	})
	if err != nil {
		return err
	}
	if task.RunBy == db.RunByAgent {
		writeJSON(w, http.StatusCreated, s.task(r.Context(), task))
		return nil
	}
	if _, err := s.Engine.Coordinator.StartTask(db.WithWorkCause(ctx, db.Cause{Kind: "schedule", ScheduleID: id}), task.ID); err != nil {
		s.log.Warn("start schedule run", "schedule", id, "task", task.ID, "err", err)
	}
	if task, err = s.Store.GetTask(ctx, task.ID); err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, s.task(r.Context(), task))
	return nil
}

// previewSchedule returns the next three fires of cron in tz.
func (s *server) previewSchedule(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Cron string `json:"cron"`
		Tz   string `json:"tz"`
	}
	if err := decode(r, &body); err != nil {
		return err
	}
	spec, err := cronexpr.Parse(body.Cron, body.Tz)
	if err != nil {
		return db.Invalid("%s", err.Error())
	}
	next := []time.Time{}
	t := time.Now()
	for range 3 {
		if t = spec.Next(t); t.IsZero() {
			break
		}
		next = append(next, t)
	}
	writeJSON(w, http.StatusOK, map[string]any{"next": next})
	return nil
}
