package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// Every launch has two phases under the task's lock. The claim authorizes and
// validates it, moves the task to launching and freezes its intent; the
// dispatch sends that intent to the harness. StartTask, LaunchTasks and
// LaunchScheduled run both before they return. StartTasks claims in the
// request and dispatches in the background (dispatch.go).

// launchTimeout bounds a claim, a batch's claims, or a dispatch.
const launchTimeout = 90 * time.Second

// launchMode is how one launch was asked for.
type launchMode struct {
	detail string
	// automatic: the release runner's policy recheck (RequireAuto).
	automatic bool
	// unattended: no person asked, so the work's stored authorizer is checked
	// and pinned (#899); a denial pauses its automation. Any other unattended
	// failure before the claim is a *db.LaunchBlocked for the runner to record.
	unattended bool
	// inventory is shared by a batch's launches.
	inventory *inventories
}

func (s *Service) StartTask(ctx context.Context, id int64) (db.Task, error) {
	return s.launch(ctx, id, launchMode{detail: "launch requested", inventory: s.newInventories()})
}

// LaunchScheduled is the scheduler's unattended start of a cron spawn, as
// its stored authorizer on a server that authorizes starts (#899).
func (s *Service) LaunchScheduled(ctx context.Context, id int64, detail string) (db.Task, error) {
	return s.launch(db.WithWorkCause(ctx, db.Cause{Kind: "scheduled_start"}), id, launchMode{detail: detail, unattended: true, inventory: s.newInventories()})
}

// launch claims task id and dispatches it.
func (s *Service) launch(ctx context.Context, id int64, how launchMode) (db.Task, error) {
	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), launchTimeout)
	defer cancel()
	t, attempt, err := s.claimLaunch(ctx, id, how)
	if err != nil {
		return t, err
	}
	t, err = s.dispatch(ctx, t, attempt)
	if how.unattended {
		// Access lost before dispatch returned it to backlog: pause it.
		err = s.automationDenied(ctx, id, err)
	}
	return t, err
}

// claimLaunch claims task id and freezes its intent, or returns the attempt
// the caller may resume when it is already launching. Nothing is sent. The
// caller holds the task's lock.
func (s *Service) claimLaunch(ctx context.Context, id int64, how launchMode) (_ db.Task, _ db.Attempt, err error) {
	var none db.Attempt
	t, e := s.store.GetTask(ctx, id)
	if e != nil {
		return t, none, e
	}
	if t.State == db.StateLaunching {
		a, e := s.store.Attempt(ctx, id, t.LaunchAttempt)
		if e != nil {
			return t, none, e
		}
		// Only the initiator's own request (or background
		// reconciliation) resumes a launch; another caller never forces it.
		// One waiting for its background dispatch is already under way.
		if ok, e := s.store.ResumeAllowed(ctx, a); e != nil {
			return t, none, e
		} else if !ok || s.dispatches.pending(id) {
			return t, none, &db.ConflictError{Code: "launch_in_progress", Msg: "This task is already launching. Wait for the launch to finish."}
		}
		return t, a, nil
	}
	claiming, claimed := false, false
	if how.unattended {
		read := &t
		defer func() {
			if err != nil && !claimed {
				err = launchBlocked(*read, claiming, err)
			}
		}()
	}
	if t.AutoMachine && t.State == db.StateBacklog {
		placed, release, e := s.place(ctx, t, how)
		defer release()
		if e != nil {
			if how.unattended {
				e = s.automationDenied(ctx, id, e)
			}
			return t, none, e
		}
		t = placed
	}
	// Start authorization before any inventory or adapter call (#898,
	// #899 for unattended starts).
	if how.unattended {
		if e := s.store.AutomationDecision(ctx, id, s.StartAccess); e != nil {
			return t, none, s.automationDenied(ctx, id, e)
		}
	} else if e := s.store.StartDecision(ctx, id, s.StartAccess); e != nil {
		return t, none, e
	}
	if t.WorkspacePin == nil {
		return t, none, db.DestinationRequired()
	}
	if !t.ConnectionActive {
		return t, none, db.DestinationUnavailable()
	}
	a, e := s.conns.Adapter(t.Connection())
	if e != nil {
		return t, none, e
	}
	// Read before the claim: the prompt names this machine's API and CLI.
	machine, e := s.store.ConnectionMachine(t.Connection())
	if e != nil {
		return t, none, e
	}
	if h := a.Health(ctx); !h.Available {
		return t, none, &db.ConflictError{Code: "connection_unavailable", Msg: h.Reason}
	}
	if _, ok := execution.As[execution.Correlator](a); s.correlates(t) && !ok {
		return t, none, &db.ConflictError{Code: "operation_unavailable", Msg: "Launch unavailable: this harness cannot reconcile a launch it does not reserve."}
	}
	if e = how.inventory.refresh(ctx, t.Connection()); e != nil {
		var failed *db.HarnessError
		if errors.As(e, &failed) {
			return t, none, &db.ConflictError{Code: "connection_unavailable", Msg: "Cannot verify the workspace. Check its connection in Settings."}
		}
		return t, none, e
	}
	config := t.ExecutionConfig
	if config == nil {
		return t, none, db.Invalid("executionConfig is required for this harness")
	}
	pin := *t.WorkspacePin
	if _, e := s.store.ResolveDestination(ctx, t.Connection(), t.WorkspaceID); e != nil {
		return t, none, e
	}
	var features execution.Capabilities
	if scoped, ok := execution.As[execution.WorkspaceFeatures](a); ok {
		features, e = scoped.FeaturesForWorkspace(ctx, pin.ExternalID, pin.Root)
	} else {
		features, e = a.Features(ctx)
	}
	if e != nil {
		return t, none, harnessErr(e)
	}
	// A blocked workspace may not have a model catalog at all.
	if op := features.Operations[execution.OpLaunch]; !op.Available {
		return t, none, &db.ConflictError{Code: "operation_unavailable", Msg: "Launch unavailable: " + op.Reason}
	}
	// Tasks planned offline may have never had their selection checked.
	if config.Model != "" || config.Mode != "" || config.Permission != "" || len(config.Options) > 0 {
		if invalid := features.ValidateConfig(*config); invalid != nil {
			return t, none, db.Invalid("%s", invalid)
		}
	}
	claiming = true
	from := []db.TaskState{db.StateBacklog, db.StateFailed, db.StateInterrupted, db.StateCancelled}
	if t.Pause.Paused() {
		from = append(from, db.StateDone) // a paused turn that ended restarts too
	}
	claim, e := s.claim(ctx, db.Transition{TaskID: id, From: from, To: db.StateLaunching, Detail: how.detail, BeginAttempt: true, RequireAuto: how.automatic,
		Automation: how.unattended, LaunchCheck: &db.LaunchCheck{ConnectionID: t.Connection(), WorkspacePin: pin, Config: config}})
	if e != nil {
		if how.unattended {
			e = s.automationDenied(ctx, id, e)
		}
		return t, none, e
	}
	if !claim.Changed {
		return t, none, db.Conflict("task is %s; cannot start", claim.From)
	}
	claimed = true
	// Only Stage's own storage from here: a batch's deadline never leaves a
	// claim half prepared.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	if t, e = s.store.GetTask(ctx, id); e != nil {
		return t, none, e // Nothing was sent: recovery prepares it.
	}
	attempt, e := s.store.Attempt(ctx, id, t.LaunchAttempt)
	if e != nil {
		return t, none, e
	}
	attempt, e = s.prepare(ctx, t, attempt, machine)
	return t, attempt, e
}

// correlates: t's harness assigns its session's ID, so its launch is found
// by a marker in the prompt.
func (s *Service) correlates(t db.Task) bool {
	d, _ := s.conns.Descriptor(t.HarnessKind())
	return d.Launch == harness.LaunchCorrelated
}

// prepare freezes the intent of t's claimed attempt a on its connection's
// machine. No adapter effect is
// allowed before it is saved, so a failure proves nothing was sent and
// returns the task to backlog.
func (s *Service) prepare(ctx context.Context, t db.Task, a db.Attempt, machine int64) (db.Attempt, error) {
	in, err := s.launchIntent(ctx, t, machine)
	if err == nil {
		err = s.store.PrepareAttempt(ctx, t.ID, a.Number, in)
	}
	if err != nil {
		record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		if e := s.store.RejectAttempt(record, a, "Launch preparation failed before dispatch. Review the error and start again."); e != nil {
			s.log.Warn("return unprepared launch to backlog", "task", t.ID, "err", e)
		}
		return a, err
	}
	return s.store.Attempt(ctx, t.ID, a.Number)
}

// launchIntent is what t's current attempt sends to the harness. Its prompt
// names machine's API and CLI.
func (s *Service) launchIntent(ctx context.Context, t db.Task, machine int64) (execution.Intent, error) {
	var in execution.Intent
	if t.ExecutionConfig == nil {
		return in, db.Invalid("executionConfig is required for this harness")
	}
	request, err := s.store.LaunchRequestID(ctx, t.ID)
	if err != nil {
		return in, err
	}
	dest, err := s.store.LaunchDestination(ctx, t.ID, t.LaunchAttempt)
	if err != nil {
		return in, err
	}
	handoff, err := s.prepareHandoff(ctx, t)
	if err != nil {
		return in, err
	}
	journal, err := s.store.JournalLaunchContext(ctx, t, journalInstructions(t, s.attribution(t.HarnessKind()), s.httpAPIOn(machine), s.cliOn(machine), s.discovery(ctx, t.ProjectID, machine)))
	if err != nil {
		return in, err
	}
	prompt := launchPrompt(t)
	if handoff != "" {
		prompt += "\n\n" + handoff
	}
	prompt += "\n\n" + journal
	images, err := s.store.TaskAttachments(ctx, t.ID)
	if err != nil {
		return in, err
	}
	in = execution.Intent{RequestID: request, ConnectionID: t.Connection(), Project: dest.ExternalProjectID, Directory: dest.Workspace, Title: sessionTitle(t), Prompt: prompt, Config: *t.ExecutionConfig, Images: []execution.Image{}}
	if s.correlates(t) {
		in.Marker = execution.LaunchMarker(request)
		in.Prompt += "\n\n" + in.Marker
	}
	for _, img := range images {
		in.Images = append(in.Images, execution.Image{Name: img.Name, MimeType: img.MimeType, Data: img.Data})
	}
	return in, nil
}

// launchBlocked is an unattended launch's failure before its claim as a
// *db.LaunchBlocked, or err itself when it is not one: the task is gone,
// its automation is paused (which keeps its own record), or the claim found
// it started, finished or no longer qualifying.
func launchBlocked(t db.Task, claiming bool, err error) error {
	b := &db.LaunchBlocked{Task: t, Err: err}
	var denied *db.ForbiddenError
	var conflict *db.ConflictError
	var invalid *db.InvalidError
	var failed *db.HarnessError
	switch {
	case errors.As(err, &denied), errors.Is(err, db.ErrAutomationPaused), errors.Is(err, db.ErrNotFound):
		return err
	case errors.As(err, &conflict):
		if claiming && (conflict.Code == "" || conflict.Code == db.CodeFinished || conflict.Code == db.CodeTreePaused) {
			return err
		}
		b.Code, b.Reason = conflict.Code, conflict.Msg
		if b.Code == "" {
			b.Code = db.BlockLaunchUnavailable
		}
	case errors.As(err, &invalid):
		b.Code, b.Reason = db.BlockInvalidConfig, invalid.Msg
	case errors.As(err, &failed):
		b.Code, b.Reason, b.Transient = db.BlockHarnessError, "Stage could not read the harness's settings: "+failed.Error(), true
	default:
		b.Code, b.Reason, b.Transient = db.BlockInternal, "Stage could not check this task before launching it. See the server log.", true
	}
	return b
}

// ConnectionReachable reports whether connection answers now. The release
// runner asks it about blocked tasks' connections, to retry them when one
// comes back.
func (s *Service) ConnectionReachable(ctx context.Context, connection int64) bool {
	a, err := s.conns.Adapter(connection)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return a.Health(ctx).Available
}

// ReconcileLaunch resumes a launching task when its retry is due: a dispatch
// whose outcome is unknown, or a claim this server never dispatched (it
// stopped first). One still waiting for its background dispatch is left to it.
func (s *Service) ReconcileLaunch(ctx context.Context, task db.Task) error {
	if s.dispatches.pending(task.ID) {
		return nil // Without waiting for a dispatch in flight, which holds the lock.
	}
	unlock := s.lock(task.ID)
	defer unlock()
	if s.dispatches.pending(task.ID) {
		return nil // Claimed while this waited.
	}
	a, err := s.store.Attempt(ctx, task.ID, task.LaunchAttempt)
	if err == nil && (a.RetryAt == nil || !time.Now().Before(*a.RetryAt)) {
		_, err = s.dispatch(ctx, task, a)
	}
	return err
}

// dispatch is resume, showing on the task why it could not be sent yet:
// recovery keeps trying it, and often no caller is left to read the error.
func (s *Service) dispatch(ctx context.Context, t db.Task, a db.Attempt) (db.Task, error) {
	got, err := s.resume(ctx, t, a)
	if err == nil || a.Phase != "prepared" || t.LastError != nil && *t.LastError == err.Error() {
		return got, err
	}
	record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	now, e := s.store.Attempt(record, t.ID, a.Number)
	if e == nil && now.Phase == "prepared" {
		e = s.store.NoteUnsent(record, now, err)
	}
	if e != nil {
		s.log.Warn("record launch error", "task", t.ID, "err", e)
	}
	return got, err
}

// resume dispatches t's attempt, or finds out what became of one dispatched
// before. The caller holds the task's lock.
func (s *Service) resume(ctx context.Context, t db.Task, attempt db.Attempt) (db.Task, error) {
	if attempt.Phase == "confirmed" || attempt.Phase == "rejected" {
		return s.store.GetTask(ctx, t.ID)
	}
	if attempt.Intent == nil && attempt.Phase == "prepared" {
		// The server stopped between the claim and its intent: nothing was
		// sent, so finish preparing the claimed start.
		machine, e := s.store.ConnectionMachine(t.Connection())
		if e != nil {
			return t, e
		}
		if attempt, e = s.prepare(ctx, t, attempt, machine); e != nil {
			return t, e
		}
	}
	if attempt.Intent == nil {
		return t, db.Conflict("Launch identity is incomplete. Link the existing session.")
	}
	// Recheck the pinned start authorization before any effect (#898).
	// Proven unsent work returns to backlog; once dispatch may have
	// happened, recovery only observes or correlates.
	observeOnly := false
	if e := s.store.AuthorizeAttempt(ctx, attempt, s.StartAccess); e != nil {
		if !errors.Is(e, db.ErrStartDenied) {
			return t, e
		}
		if attempt.Phase == "prepared" {
			return s.rejectDenied(ctx, t, attempt)
		}
		observeOnly = true
	}
	if observeOnly && attempt.Intent.Marker == "" {
		record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer done()
		if err := s.store.Unconfirmed(record, attempt, db.ErrStartDenied, nil); err != nil {
			return t, err
		}
		t, _ = s.store.GetTask(record, t.ID)
		return t, db.ErrStartDenied
	}
	active, e := s.store.ConnectionActive(attempt.Intent.ConnectionID)
	if e != nil {
		return t, e
	}
	if !active {
		return t, db.ConnectionRetired()
	}
	a, e := s.conns.Adapter(attempt.Intent.ConnectionID)
	if e != nil {
		return t, e
	}
	call, cancel := context.WithTimeout(ctx, s.LaunchAttemptTimeout)
	defer cancel()
	workspaces, e := a.Workspaces(call)
	if e != nil {
		return t, harnessErr(e)
	}
	verified := false
	for _, w := range workspaces {
		if w.ID == attempt.Intent.Project && w.WorkspaceRoot == attempt.Intent.Directory && w.DeletedAt == nil && w.ArchivedAt == nil {
			verified = true
		}
	}
	if !verified {
		return t, db.Conflict("The original launch workspace changed. Restore it before reconciling this attempt.")
	}
	// denied: a checkpoint save was refused for lost start authorization;
	// unsent: no save had succeeded yet, so nothing was dispatched.
	var denied, unsent bool
	save := func(ctx context.Context, cp execution.Checkpoint) error {
		phase := attempt.Phase
		err := s.store.SaveCheckpoint(ctx, &attempt, cp, s.StartAccess)
		if errors.Is(err, db.ErrStartDenied) {
			denied, unsent = true, phase == "prepared"
		}
		return err
	}
	var o execution.Observation
	if attempt.Intent.Marker != "" {
		o, e = s.correlated(call, a, &attempt, save)
	} else {
		for retry := 0; retry < 2; retry++ {
			o, e = a.Launch(call, *attempt.Intent, attempt.Checkpoint, save)
			var rejected *execution.Rejected
			if e == nil || denied || errors.As(e, &rejected) || call.Err() != nil {
				break
			}
		}
	}
	if denied && unsent && e != nil {
		return s.rejectDenied(ctx, t, attempt)
	}
	if denied && e != nil {
		e = db.ErrStartDenied
	}
	// Record the outcome even after the external timeout.
	record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if e == nil {
		e = s.CheckObservation(t.HarnessKind(), o)
	}
	if e == nil && (o.Session.ConnectionID != attempt.Intent.ConnectionID || o.Project != attempt.Intent.Project) {
		e = errors.New("launch returned a different destination")
	}
	if e != nil {
		var rejection *execution.Rejected
		if errors.As(e, &rejection) {
			if err := s.store.RejectAttempt(record, attempt, e.Error()); err != nil {
				return t, err
			}
		} else {
			if err := s.store.Unconfirmed(record, attempt, e, nil); err != nil {
				return t, err
			}
		}
		t, _ = s.store.GetTask(record, t.ID)
		if errors.Is(e, db.ErrStartDenied) {
			return t, e
		}
		return t, harnessErr(e)
	}
	// The harness returned a session; a failure to record it keeps the
	// attempt unconfirmed with the cause, a backoff and the session seen.
	change := workevent.TaskChange{TaskID: t.ID, From: db.StateLaunching, To: db.TaskState(o.State),
		Detail: "execution confirmed", Attribution: db.WorkAttribution(db.AttemptOutcome(record, attempt, &o.Session))}
	if e = s.putObservation(record, o); e == nil {
		e = s.finishLaunch(record, attempt, o, change)
	}
	if e != nil {
		if err := s.store.Unconfirmed(record, attempt, e, db.Observed(o)); err != nil {
			return t, errors.Join(e, err)
		}
		return t, e
	}
	if s.OnTransition != nil {
		s.OnTransition(record, change)
	}
	return s.store.GetTask(record, t.ID)
}

// finishLaunch records a launch's outcome with its notification. The outcome
// matters more: the harness already runs the session, so when only the
// notification fails the outcome commits without it.
func (s *Service) finishLaunch(ctx context.Context, attempt db.Attempt, o execution.Observation, change workevent.TaskChange) error {
	err := s.Recorder.Write(ctx, s.store, func(tx *db.Store) ([]workevent.Notice, error) {
		return []workevent.Notice{{Task: &change}}, tx.FinishAttempt(ctx, attempt, o, false)
	})
	var unsaved *workevent.NoticeError
	if !errors.As(err, &unsaved) {
		return err
	}
	s.log.Error("launch outcome recorded without its notification", "task", attempt.TaskID, "attempt", attempt.Number, "state", o.State, "err", unsaved.Err)
	alone, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	return s.store.FinishAttempt(alone, attempt, o, false)
}

// automationDenied pauses task id's automation when an unattended start
// was refused because its stored authorizer lost access (#899), so the
// runners stop selecting it; it returns err.
func (s *Service) automationDenied(ctx context.Context, id int64, err error) error {
	if !errors.Is(err, db.ErrStartDenied) {
		return err
	}
	record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if paused, e := s.store.RecheckAutomation(record, id, s.StartAccess); e != nil {
		s.log.Warn("pause automation", "task", id, "err", e)
	} else if paused {
		s.log.Info("automatic start paused: authorizer lost access", "task", id)
	}
	return err
}

// rejectDenied returns a proven unsent attempt to backlog after its start
// authorization was lost (#898).
func (s *Service) rejectDenied(ctx context.Context, t db.Task, attempt db.Attempt) (db.Task, error) {
	record, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	if err := s.store.RejectAttempt(record, attempt, db.ErrStartDenied.Msg); err != nil {
		return t, err
	}
	t, _ = s.store.GetTask(record, t.ID)
	return t, db.ErrStartDenied
}

// correlated dispatches a correlated launch once: the dispatch is recorded
// (the attempt leaves prepared) before the harness creates anything. Once
// dispatched, the outcome is found by the intent's marker and never launched
// again; not found keeps the attempt unconfirmed until the user links it.
func (s *Service) correlated(ctx context.Context, a execution.Launcher, attempt *db.Attempt, save execution.SaveCheckpoint) (execution.Observation, error) {
	if attempt.Phase == "prepared" {
		if err := save(ctx, attempt.Checkpoint); err != nil {
			return execution.Observation{}, err
		}
		return a.Launch(ctx, *attempt.Intent, attempt.Checkpoint, save)
	}
	c, ok := execution.As[execution.Correlator](a)
	if !ok {
		return execution.Observation{}, errors.New("this harness cannot find a correlated launch; link the session")
	}
	o, err := c.Correlate(ctx, *attempt.Intent)
	if errors.Is(err, execution.ErrNotFound) {
		return o, errors.New("no session carries this launch's marker; if it started, link the session")
	}
	return o, err
}

// sessionTitle names the harness session without changing the task or its prompt.
func sessionTitle(t db.Task) string {
	prefix := fmt.Sprintf("#%d · ", t.ID)
	return prefix + strings.TrimPrefix(t.Title, prefix)
}

// launchPrompt is the task's prompt, or its title when the prompt is blank
// (a backlog item planned with a title only, ADR 0019).
func launchPrompt(t db.Task) string {
	if strings.TrimSpace(t.Prompt) == "" {
		return t.Title
	}
	return t.Prompt
}
