package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/cronexpr"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type (
	// Schedule is a recurring task template (docs/api.md "Schedules").
	Schedule = store.Schedule
	// ScheduleRun is one fire of a schedule.
	ScheduleRun = store.ScheduleRun
	// ScheduleFilter: ProjectID; DueBefore = unpaused with next_run_at <= it.
	ScheduleFilter = store.ScheduleFilter
	// DueTask is a cron-spawned task that was never launched.
	DueTask = store.DueTask
)

// Schedule run outcomes.
const (
	RunStarted = "started"
	// RunReady: a fire of a schedule run by agent spawned a task for an
	// agent to pick up; nothing launches it (ADR 0024).
	RunReady   = "ready"
	RunSkipped = "skipped"
	RunMissed  = "missed"
	RunManual  = "manual"
)

func (s *Store) GetSchedule(ctx context.Context, id int64) (Schedule, error) {
	schedule, err := read(ctx, s, func(tx store.Tx) (Schedule, error) {
		if err := guardWork(ctx, tx, WorkSchedule, id); err != nil {
			return Schedule{}, err
		}
		sc, err := tx.Schedules().Get(ctx, id)
		if err != nil {
			return sc, err
		}
		marked := []Schedule{sc}
		err = markScheduleAutomation(ctx, tx, marked)
		return marked[0], err
	})
	schedule.WorkspaceID = selectorOf(connID(schedule.ConnectionID), schedule.WorkspacePin)
	return schedule, err
}

// ListSchedules orders by next fire (paused last), then id.
func (s *Store) ListSchedules(ctx context.Context, f ScheduleFilter) ([]Schedule, error) {
	f.Viewer = viewerFilter(ctx)
	return read(ctx, s, func(tx store.Tx) ([]Schedule, error) {
		schedules, err := tx.Schedules().List(ctx, f)
		if err != nil {
			return nil, err
		}
		return schedules, markScheduleAutomation(ctx, tx, schedules)
	})
}

// NewSchedule is a validated create input (cron and tz already parse).
// ConnectionID 0 names no harness connection: then the schedule has no
// workspace, and one run by Stage is saved paused (a draft, ADR 0019; run by
// agent it needs none, ADR 0024). A nil ExecutionConfig takes the connection's
// Stage defaults when it has any, else the harness defaults
// (withNewTaskDefaults). RunBy "" is stage.
type NewSchedule struct {
	RunBy           RunBy
	ConnectionID    int64
	ExecutionConfig *execution.Config
	// DefaultsResolved: as NewTask.DefaultsResolved.
	DefaultsResolved bool
	OriginSession    *SessionRef
	ProjectID        int64
	BindingID        *int64
	WorkspaceID      string
	Title            string
	Prompt           string
	Notes            string
	AttachmentIDs    []int64
	Cron             string
	Tz               string
	Paused           bool
	// Visibility: team ("") or private (the creator's own; ADR 0033). Each
	// spawned task takes it.
	Visibility Visibility
}

// nextRun is the first fire after now, or nil while paused.
func nextRun(cron, tz string, paused bool, now time.Time) (*time.Time, error) {
	spec, err := cronexpr.Parse(cron, tz)
	if err != nil {
		return nil, Invalid("%s", err.Error())
	}
	if paused {
		return nil, nil
	}
	n := spec.Next(now)
	if n.IsZero() {
		return nil, nil
	}
	return &n, nil
}

func (s *Store) CreateSchedule(ctx context.Context, in NewSchedule) (Schedule, error) {
	if err := validateScheduleNotes(in.Notes); err != nil {
		return Schedule{}, err
	}
	next, err := nextRun(in.Cron, in.Tz, in.Paused, time.Now())
	if err != nil {
		return Schedule{}, err
	}
	runBy := in.RunBy
	if runBy == "" {
		runBy = RunByStage
	}
	if !runBy.Valid() {
		return Schedule{}, Invalid("invalid runBy %q (want stage|agent)", runBy)
	}
	visibility, owner, err := creationScope(ctx, in.Visibility)
	if err != nil {
		return Schedule{}, err
	}
	id, err := write(ctx, s, func(tx store.Tx) (int64, error) {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return 0, err
		}
		connection := in.ConnectionID
		config := in.ExecutionConfig
		var project int64
		var pin *WorkspacePin
		if connection == 0 {
			if in.BindingID != nil || in.WorkspaceID != "" || !in.Paused && runBy != RunByAgent {
				return 0, DestinationRequired()
			}
			config = nil
			project, err = projectID(ctx, tx, in.ProjectID)
		} else {
			if err := connectionUsable(ctx, tx, connection); err != nil {
				return 0, err
			}
			project, pin, err = creationDestination(ctx, tx, connection, in.ProjectID, in.BindingID, in.WorkspaceID)
			if err == nil && !in.DefaultsResolved {
				// A new schedule resolves its config against the connection's
				// Stage defaults once, here; its spawned tasks copy the stored
				// config and never re-resolve.
				config, err = withNewTaskDefaults(ctx, tx, connection, config)
			}
		}
		if err != nil {
			return 0, err
		}
		if err := teamProject(ctx, tx, project); err != nil {
			return 0, err
		}
		if err := teamConnection(ctx, tx, connection); err != nil {
			return 0, err
		}
		if config == nil {
			config = &execution.Config{Options: []execution.ModelOption{}}
		}
		var originID *int64
		if in.OriginSession != nil {
			value, err := ensureSession(ctx, tx, *in.OriginSession)
			if err != nil {
				return 0, err
			}
			originID = &value
		}
		id, err := tx.Schedules().Insert(ctx, store.ScheduleInsert{
			ProjectID: project, BindingID: in.BindingID, WorkspacePin: pin, Title: in.Title, Prompt: in.Prompt,
			Notes: in.Notes, Cron: strings.TrimSpace(in.Cron), Tz: in.Tz, Paused: in.Paused, RunBy: runBy, NextRunAt: next,
			OriginSessionID: originID, ExecutionConfig: config,
			ConnectionID: connRef(connection), CreatedBy: ActingUser(ctx), SourceMachineID: ActingMachine(ctx),
		})
		if err != nil {
			return 0, err
		}
		if err := setCreatedScope(ctx, tx, WorkSchedule, id, visibility, owner); err != nil {
			return 0, err
		}
		if len(in.AttachmentIDs) > 0 {
			if err := setOwned(ctx, tx, store.OwnerSchedule, id, in.AttachmentIDs); err != nil {
				return 0, err
			}
		}
		return id, authorizeCreated(ctx, tx, WorkSchedule, id)
	})
	if err != nil {
		return Schedule{}, err
	}
	return s.GetSchedule(ctx, id)
}

// SchedulePatch is a partial schedule update (JSON body of PATCH
// /api/schedules/:id). A null connectionId clears the harness connection,
// the workspace and the execution config; a schedule run by Stage must then
// be paused.
type SchedulePatch struct {
	// Validated: the Validated* fields hold the destination the API checked
	// the patch against (ValidatedConnection 0: none).
	Validated           bool                       `json:"-"`
	ValidatedConnection int64                      `json:"-"`
	ValidatedProject    int64                      `json:"-"`
	ValidatedBinding    *int64                     `json:"-"`
	ValidatedWorkspace  *WorkspacePin              `json:"-"`
	ConnectionID        Optional[int64]            `json:"connectionId"`
	ExecutionConfig     Optional[execution.Config] `json:"executionConfig"`
	ProjectID           Optional[int64]            `json:"projectId"`
	BindingID           Optional[int64]            `json:"bindingId"`
	WorkspaceID         Optional[string]           `json:"workspaceId"`
	Title               Optional[string]           `json:"title"`
	Prompt              Optional[string]           `json:"prompt"`
	Notes               Optional[string]           `json:"notes"`
	AttachmentIDs       Optional[[]int64]          `json:"attachmentIds"` // the exact image set; null = none
	Cron                Optional[string]           `json:"cron"`
	Tz                  Optional[string]           `json:"tz"`
	Paused              Optional[bool]             `json:"paused"`
	RunBy               Optional[RunBy]            `json:"runBy"`
}

// UpdateSchedule applies a validated patch. Changing cron, tz or paused
// recomputes next_run_at from now (a resume never fires a missed time).
func (s *Store) UpdateSchedule(ctx context.Context, id int64, p SchedulePatch) (Schedule, error) {
	if p.Notes.Set {
		if err := validateScheduleNotes(p.Notes.V); err != nil {
			return Schedule{}, err
		}
	}
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := guardWork(ctx, tx, WorkSchedule, id); err != nil {
			return err
		}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if err := tx.Schedules().Lock(ctx, id); err != nil {
			return err
		}
		guard, err := guardInputs(ctx, tx, nil, []int64{id})
		if err != nil {
			return err
		}
		e, err := tx.Schedules().EditState(ctx, id)
		if err != nil {
			return err
		}
		cron, tz, paused, runBy := e.Cron, e.Tz, e.Paused, e.RunBy
		if p.RunBy.Set {
			if p.RunBy.Null || !p.RunBy.V.Valid() {
				return Invalid("runBy must be stage or agent")
			}
			runBy = p.RunBy.V
		}
		if p.Validated && (connID(e.ConnectionID) != p.ValidatedConnection || e.ProjectID != p.ValidatedProject ||
			!equalPtr(e.BindingID, p.ValidatedBinding) || !equalPtr(e.WorkspacePin, p.ValidatedWorkspace)) {
			return Conflict("The destination changed during editing. Refresh and choose the task settings again.")
		}
		if p.AttachmentIDs.Set {
			if err := setOwned(ctx, tx, store.OwnerSchedule, id, p.AttachmentIDs.V); err != nil {
				return err
			}
		}
		u := store.ScheduleUpdate{ConnectionID: p.ConnectionID, ExecutionConfig: p.ExecutionConfig, ProjectID: p.ProjectID,
			Title: p.Title, Prompt: p.Prompt, Notes: p.Notes}
		if p.RunBy.Set && p.RunBy.V != e.RunBy {
			u.RunBy = Optional[RunBy]{Set: true, V: runBy}
		}
		nextConnection := e.ConnectionID
		if p.Paused.Set {
			paused = p.Paused.V
		}
		if p.ConnectionID.Null {
			if p.WorkspaceID.Set && !p.WorkspaceID.Null || p.BindingID.Set && !p.BindingID.Null {
				return DestinationRequired()
			}
			if e.ConnectionID != nil {
				u.ExecutionConfig = Optional[execution.Config]{Set: true, V: execution.Config{Options: []execution.ModelOption{}}}
			}
			nextConnection = nil
		} else if p.ConnectionID.Set {
			if err := checkDestinationChange(ctx, tx, connID(e.ConnectionID), p.ConnectionID.V, p.ExecutionConfig); err != nil {
				return err
			}
			if err := teamConnection(ctx, tx, p.ConnectionID.V); err != nil {
				return err
			}
			nextConnection = &p.ConnectionID.V
		}
		if nextConnection == nil && !paused && runBy == RunByStage {
			// A schedule run by Stage with no harness is a paused draft until
			// it has one; run by agent it needs none.
			return DestinationRequired()
		}
		if u.ProjectID.Set {
			u.ProjectID.V, err = projectID(ctx, tx, u.ProjectID.V)
			if err != nil {
				return err
			}
			if err := teamProject(ctx, tx, u.ProjectID.V); err != nil {
				return err
			}
		}
		var follow Optional[int64]
		follow, u.BindingID, u.WorkspacePin, err = destinationPatch(ctx, tx, e.ProjectID, connID(e.ConnectionID), e.WorkspacePin, u.ProjectID, p.ConnectionID, p.BindingID, p.WorkspaceID)
		if err != nil {
			return err
		}
		if follow.Set {
			u.ProjectID = follow
		}
		if p.Cron.Set || p.Tz.Set || p.Paused.Set {
			if p.Cron.Set {
				cron = strings.TrimSpace(p.Cron.V)
				u.Cron = Optional[string]{Set: true, V: cron}
			}
			if p.Tz.Set {
				tz = p.Tz.V
				u.Tz = Optional[string]{Set: true, V: tz}
			}
			if p.Paused.Set {
				u.Paused = Optional[bool]{Set: true, V: paused}
			}
			next, err := nextRun(cron, tz, paused, time.Now())
			if err != nil {
				return err
			}
			u.NextRunAt = Optional[time.Time]{Set: true, Null: next == nil}
			if next != nil {
				u.NextRunAt.V = *next
			}
		}
		if !u.ConnectionID.Set && !u.ExecutionConfig.Set && !p.ProjectID.Set && !u.BindingID.Set && !u.WorkspacePin.Set && !p.Title.Set && !p.Prompt.Set &&
			!p.Notes.Set && !u.NextRunAt.Set && !p.AttachmentIDs.Set && !u.RunBy.Set {
			return guard.settle(ctx, tx)
		}
		if err := tx.Schedules().Update(ctx, id, u); err != nil {
			return err
		}
		return guard.settle(ctx, tx)
	})
	if err != nil {
		return Schedule{}, err
	}
	return s.GetSchedule(ctx, id)
}

// DeleteSchedule removes a schedule, its runs and images; spawned tasks stay
// (schedule_id becomes NULL).
func (s *Store) DeleteSchedule(ctx context.Context, id int64) error {
	found, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		if err := guardWork(ctx, tx, WorkSchedule, id); err != nil {
			return false, err
		}
		return tx.Schedules().Delete(ctx, id)
	})
	if err == nil && !found {
		return ErrNotFound
	}
	return err
}

// ScheduleRuns returns the newest limit runs, each with its spawned task.
func (s *Store) ScheduleRuns(ctx context.Context, id int64, limit int) ([]ScheduleRun, error) {
	return read(ctx, s, func(tx store.Tx) ([]ScheduleRun, error) {
		if err := guardWork(ctx, tx, WorkSchedule, id); err != nil {
			return nil, err
		}
		runs, err := tx.Schedules().Runs(ctx, id, limit)
		if err != nil {
			return nil, err
		}
		var ids []int64
		for _, r := range runs {
			if r.TaskID != nil {
				ids = append(ids, *r.TaskID)
			}
		}
		if len(ids) == 0 {
			return runs, nil
		}
		tasks, err := tx.Tasks().ByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		if err := markTasks(ctx, tx, tasks); err != nil {
			return nil, err
		}
		byID := make(map[int64]Task, len(tasks))
		for _, t := range tasks {
			byID[t.ID] = t
		}
		for i, r := range runs {
			if r.TaskID == nil {
				continue
			}
			if t, ok := byID[*r.TaskID]; ok {
				runs[i].Task = &t
			}
		}
		return runs, nil
	})
}

func validateScheduleNotes(notes string) error {
	if !utf8.ValidString(notes) || len(notes) > 16*1024 {
		return Invalid("notes: UTF-8, at most 16 KiB")
	}
	return nil
}

// Legacy templates had no size limit. Number their parts without dropping text,
// including whitespace-only chunks, while keeping each note within 16 KiB.
func scheduleNoteParts(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if len(text) <= 16*1024 {
		return []string{text}
	}
	const heading = "Schedule template (part %d of %d)\n\n"
	// Byte length bounds both the part count and its widest possible number.
	limit := 16*1024 - len(fmt.Sprintf(heading, len(text), len(text)))
	var parts []string
	for len(text) > 0 {
		end := min(limit, len(text))
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end--
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	for i := range parts {
		parts[i] = fmt.Sprintf(heading, i+1, len(parts)) + parts[i]
	}
	return parts
}

// spawnTask inserts a standalone backlog task from schedule id's config and
// images, run by the schedule's run by (agent: an agent picks it up). The
// task and its initial notes attribute to the schedule's creator.
func (s *Store) spawnTask(ctx context.Context, tx store.Tx, id int64) (int64, error) {
	tpl, err := tx.Schedules().Template(ctx, id)
	if err != nil {
		return 0, err
	}
	// Run by agent, a schedule may name no destination (ADR 0024); one it
	// names must still resolve.
	if tpl.ConnectionID != nil || tpl.RunBy != RunByAgent {
		if _, err := verifiedPin(ctx, tx, connID(tpl.ConnectionID), tpl.WorkspacePin); err != nil {
			return 0, err
		}
	}
	in := NewTask{ProjectID: tpl.ProjectID, BindingID: tpl.BindingID, Title: tpl.Title, Prompt: tpl.Prompt,
		ConnectionID: connID(tpl.ConnectionID), workspacePin: tpl.WorkspacePin, OriginSession: tpl.OriginSession, ExecutionConfig: tpl.ExecutionConfig,
		RunBy: tpl.RunBy}
	notes := tpl.Notes
	// The task keeps the schedule's team, visibility and owner (ADR 0033);
	// attribution stays the creator's, below.
	if in.scope, err = sourceScope(ctx, tx, WorkSchedule, id); err != nil {
		return 0, err
	}
	// The schedule spawns the task, not the request that ran it: no source
	// machine.
	ctx = withoutMachine(WithUser(WithAttribution(ctx, WorkAttribution(ctx)), tpl.CreatedBy))
	in.ScheduleID = &id
	return s.insertTask(ctx, tx, in, func(tx store.Tx, task int64) error {
		if err := tx.Attachments().CopyToTask(ctx, store.OwnerSchedule, id, task); err != nil {
			return err
		}
		parts := scheduleNoteParts(notes)
		for i, text := range parts {
			key := "initial-note"
			if len(parts) > 1 {
				key = fmt.Sprintf("initial-note-%d", i+1)
			}
			if _, err := appendNote(ctx, tx, JournalOwner{TaskID: &task}, AppendNoteInput{Text: text, RequestID: key, SourceSession: in.OriginSession}); err != nil {
				return err
			}
		}
		return nil
	})
}

// DueSchedules: unpaused schedules run by runBy (of connection; 0 = any)
// whose next fire is at or before now.
func (s *Store) DueSchedules(ctx context.Context, now time.Time, connection int64, runBy RunBy) ([]int64, error) {
	return read(ctx, s, func(tx store.Tx) ([]int64, error) { return tx.Schedules().Due(ctx, now, connection, runBy) })
}

// PendingLaunches: tasks a cron fire spawned that were never launched or
// held, oldest fire first (connection 0: any; archived tasks wait). The
// scheduler launches them, so a crash between spawn and launch still
// launches the task on restart.
func (s *Store) PendingLaunches(ctx context.Context, connection int64) ([]DueTask, error) {
	return read(ctx, s, func(tx store.Tx) ([]DueTask, error) { return tx.Schedules().PendingLaunches(ctx, connection) })
}

// scheduledStart derives a spawned task's launch from its creation event.
// Old tasks can lack a recorded source.
func scheduledStart(ctx context.Context, tx store.Tx, taskID int64) (context.Context, error) {
	events, err := tx.Tasks().Events(ctx, taskID)
	if err != nil {
		return ctx, err
	}
	cause := Cause{Kind: "scheduled_start", TaskID: taskID}
	for _, e := range events {
		if e.FromState != nil {
			continue
		}
		kind := "system"
		if e.Actor.Kind == "cron" && e.Cause != nil {
			kind = "cron"
			cause.ScheduleID = e.Cause.ScheduleID
		}
		return AutomatedWork(ctx, kind, cause, e.Attribution), nil
	}
	return AutomatedWork(ctx, "system", cause, Attribution{}), nil
}

// FireResult is what FireSchedule did ("" outcome: not due, nothing written).
type FireResult struct {
	Outcome string
	TaskID  *int64
}

// FireSchedule handles one due fire of schedule id at now, in one
// transaction with the row locked (docs/api.md "Schedule rules"): a fire
// older than grace is recorded missed; a previous spawned task still pending,
// waiting for an agent or active skips it; else a task is spawned and its run
// recorded in the same transaction: started (run by Stage: the scheduler
// then launches it, PendingLaunches) or ready (run by agent: nothing
// launches it). next_run_at always advances past now.
func (s *Store) FireSchedule(ctx context.Context, id int64, now time.Time, grace time.Duration) (FireResult, error) {
	return s.fire(ctx, id, now, grace, time.Time{}, nil)
}

// FireScheduleAuthorized is FireSchedule authorizing starts (#899). A due
// fire before since (the installation claim) is recorded missed even when
// the normal scheduler grace period has not elapsed. A schedule run by Stage fires only while its
// stored authorizer is authorized for its current instructions and can
// still start it (fireGate); each task it spawns records that authorizer.
// A paused fire records a skipped run and stops the schedule's next fire
// until a member who can start it confirms it. Personal mode fires as
// FireSchedule.
func (s *Store) FireScheduleAuthorized(ctx context.Context, id int64, now time.Time, grace time.Duration, since time.Time, access StartAccess) (FireResult, error) {
	return s.fire(ctx, id, now, grace, since, &fireAuthorization{access: access})
}

// fireAuthorization is a fire's start authorization (#899).
type fireAuthorization struct {
	access StartAccess
}

func (s *Store) fire(ctx context.Context, id int64, now time.Time, grace time.Duration, since time.Time, auth *fireAuthorization) (FireResult, error) {
	ctx = AutomatedWork(ctx, "cron", Cause{Kind: "schedule", ScheduleID: id}, Attribution{})
	var res FireResult
	err := s.e.Write(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		res = FireResult{}
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if auth != nil {
			// Hold the installation against revocations until commit,
			// before the schedule row (the order revocations take).
			if _, err := loadStartFacts(ctx, tx, true); err != nil {
				return err
			}
		}
		sc := tx.Schedules()
		// One spawn per fire time: the next fire advances under the lock.
		if err := sc.Lock(ctx, id); err != nil {
			return err
		}
		fs, err := sc.FireState(ctx, id)
		if err != nil {
			return err
		}
		cron, tz, paused, next, runBy := fs.Cron, fs.Tz, fs.Paused, fs.NextRunAt, fs.RunBy
		if paused || next == nil || next.After(now) {
			return nil
		}
		spec, err := cronexpr.Parse(cron, tz)
		if err != nil {
			return fmt.Errorf("schedule %d: %w", id, err)
		}
		fireAt := *next
		advance := spec.Next(now)
		var authorizer *AttemptIdentity
		switch {
		case fireAt.Before(since) || now.Sub(fireAt) > grace:
			n := 0
			for t := fireAt; !t.IsZero() && !t.After(now) && n < 100000; t = spec.Next(t) {
				n++
			}
			detail := fmt.Sprintf("missed %d fires", n)
			if n == 1 {
				detail = "missed 1 fire"
			}
			res.Outcome = RunMissed
			err = sc.InsertRun(ctx, id, fireAt, RunMissed, nil, detail, WorkAttribution(ctx))
		default:
			var prev store.PendingSpawn
			prev, err = sc.PendingTask(ctx, id)
			switch {
			case err == nil:
				res.Outcome = RunSkipped
				err = sc.InsertRun(ctx, id, fireAt, RunSkipped, nil, fmt.Sprintf("#%d still %s", prev.ID, pendingWords(prev)), WorkAttribution(ctx))
			case errors.Is(err, ErrNotFound):
				if auth != nil {
					// A fire that would spawn needs its authorization
					// (#899); a paused one stops the schedule.
					var stop string
					if authorizer, stop, err = fireGate(ctx, tx, id, runBy, auth.access); err != nil {
						return err
					}
					if stop != "" {
						res.Outcome = RunSkipped
						if err := sc.InsertRun(ctx, id, fireAt, RunSkipped, nil, stop, WorkAttribution(ctx)); err != nil {
							return err
						}
						return sc.SetNextRun(ctx, id, nil)
					}
				}
				var task int64
				task, err = s.spawnTask(ctx, tx, id)
				if err != nil {
					var conflict *ConflictError
					if !errors.As(err, &conflict) || (conflict.Code != "destination_required" && conflict.Code != "destination_unavailable") {
						return err
					}
					res.Outcome = RunSkipped
					err = sc.InsertRun(ctx, id, fireAt, RunSkipped, nil, conflict.Msg, WorkAttribution(ctx))
					break
				}
				if authorizer != nil {
					// The spawn starts as the schedule's authorizer (#899).
					if err = tx.Scopes().SetAutomation(ctx, WorkTask, task, authorizedBy(authorizer.InitiatorUserID, 0)); err != nil {
						return err
					}
				}
				outcome := RunStarted
				if runBy == RunByAgent {
					outcome = RunReady
				}
				res.Outcome, res.TaskID = outcome, &task
				err = sc.InsertRun(ctx, id, fireAt, outcome, &task, "", WorkAttribution(ctx))
			}
		}
		if err != nil {
			return err
		}
		var nextAt *time.Time
		if !advance.IsZero() {
			nextAt = &advance
		}
		return sc.SetNextRun(ctx, id, nextAt)
	})
	if err != nil {
		return FireResult{}, err
	}
	return res, nil
}

// pendingWords renders a pending spawn for run details ("needs input",
// "pending", "waiting for an agent").
func pendingWords(p store.PendingSpawn) string {
	if p.State == StateBacklog {
		if p.RunBy == RunByAgent {
			return "waiting for an agent"
		}
		return "pending"
	}
	return strings.ReplaceAll(string(p.State), "_", " ")
}

// RunScheduleNow spawns a backlog task from the schedule and records a
// manual run; the caller starts it when the schedule is run by Stage (the
// task's RunBy), or notifies it ready when run by agent.
func (s *Store) RunScheduleNow(ctx context.Context, id int64) (Task, error) {
	ctx = WithWorkCause(ctx, Cause{Kind: "schedule", ScheduleID: id})
	var task int64
	err := s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if err := tx.Schedules().Lock(ctx, id); err != nil {
			return err
		}
		exists, err := tx.Schedules().Exists(ctx, id)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		if err := guardWork(ctx, tx, WorkSchedule, id); err != nil {
			return err
		}
		if err := runNowAllowed(ctx, tx, id); err != nil {
			return err
		}
		if task, err = s.spawnTask(ctx, tx, id); err != nil {
			return err
		}
		return tx.Schedules().InsertRun(ctx, id, time.Now(), RunManual, &task, "run now", WorkAttribution(ctx))
	})
	if err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, task)
}

// runNowAllowed: on a Teams request, Run now of a schedule run by Stage
// needs the requester's own start at its destination, decided before
// anything is spawned (#899). Recurring authorization is untouched.
func runNowAllowed(ctx context.Context, tx store.Tx, id int64) error {
	on, err := teamsRequest(ctx, tx)
	if err != nil || !on {
		return err
	}
	sc, err := tx.Schedules().Get(ctx, id)
	if err != nil || sc.RunBy != RunByStage {
		return err
	}
	identity, _, _ := requestIdentity(ctx)
	if identity == nil {
		return ErrStartDenied
	}
	dst, err := scheduleDestination(ctx, tx, sc)
	if err != nil {
		return err
	}
	v, err := newDestinations(tx, requestAccess(ctx), *identity).check(ctx, dst)
	if err != nil {
		return err
	}
	switch v {
	case verdictAllowed:
		return nil
	case verdictRequired:
		return DestinationRequired()
	}
	return ErrStartDenied
}

// fireGate decides a due fire of schedule id (run by runBy) under its
// stored authorization, inside the fire's transaction (#899). It returns
// the authorizer a Stage spawn starts as, or a stop detail: the fire is
// skipped and the schedule stops until confirmed. Run by Stage it needs
// automation authorized for the current revision whose authorizer still
// sees the schedule and may use its destination (a denial pauses it,
// access_lost); an inactive or missing destination is left to the spawn's
// own checks. Run by agent it dispatches nothing: it needs only its team
// scope and, for private work, its owner's membership. Personal mode
// fires unchecked.
func fireGate(ctx context.Context, tx store.Tx, id int64, runBy RunBy, access StartAccess) (*AttemptIdentity, string, error) {
	f, err := loadStartFacts(ctx, tx, false)
	if err != nil || f.personal {
		return nil, "", err
	}
	w, err := tx.Scopes().WorkScope(ctx, WorkSchedule, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, "Paused: the schedule has no team.", nil
	}
	if err != nil {
		return nil, "", err
	}
	if runBy == RunByAgent {
		if w.Automation != nil && w.Automation.State == AutomationAccessLost {
			return nil, pausedDetail(AutomationAccessLost), nil
		}
		if w.Visibility != VisibilityPrivate || w.OwnerUserID == nil {
			return nil, "", nil
		}
		_, err := tx.Access().ActiveMembership(ctx, w.TeamID, *w.OwnerUserID)
		if err == nil {
			return nil, "", nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return nil, "", err
		}
		if w.Automation != nil {
			a := *w.Automation
			a.State = AutomationAccessLost
			if err := tx.Scopes().SetAutomation(ctx, WorkSchedule, id, a); err != nil {
				return nil, "", err
			}
		}
		return nil, "Paused: the private schedule's owner is no longer in the team.", nil
	}
	if reason := pauseReason(w.Automation); reason != "" {
		return nil, pausedDetail(reason), nil
	}
	identity := AttemptIdentity{TeamID: w.TeamID, InitiatorUserID: *w.Automation.AuthorizerUserID, Kind: InitiatorAutomation}
	sc, err := tx.Schedules().Get(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dst, err := scheduleDestination(ctx, tx, sc)
	if err != nil {
		return nil, "", err
	}
	v, err := authorizerVerdict(ctx, tx, newDestinations(tx, access, identity), identity, WorkSchedule, id, dst)
	if err != nil {
		return nil, "", err
	}
	if v == verdictDenied {
		if err := pauseLost(ctx, tx, WorkSchedule, id); err != nil {
			return nil, "", err
		}
		return nil, pausedDetail(AutomationAccessLost), nil
	}
	return &identity, "", nil
}

// pausedDetail is a skipped run's detail for an automation pause reason.
func pausedDetail(reason string) string {
	switch reason {
	case AutomationAccessLost:
		return "Paused: its authorizer can no longer start it. A member who can start it must confirm."
	case AutomationConfirmationRequired:
		return "Paused: its instructions changed. A member who can start it must confirm."
	}
	return "Paused: a member who can start it must confirm it."
}
