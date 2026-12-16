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

func (s *Service) StartTask(ctx context.Context, id int64) (db.Task, error) {
	return s.launch(ctx, id, "launch requested", false, false)
}

// LaunchTask is the release runner's unattended start of a released tree
// member: on a server that authorizes starts it runs as the member's
// stored authorizer (#899).
func (s *Service) LaunchTask(ctx context.Context, id int64) (db.Task, error) {
	return s.launch(ctx, id, "launch requested", true, true)
}

// LaunchScheduled is the scheduler's unattended start of a cron spawn, as
// its stored authorizer on a server that authorizes starts (#899).
func (s *Service) LaunchScheduled(ctx context.Context, id int64, detail string) (db.Task, error) {
	return s.launch(db.WithWorkCause(ctx, db.Cause{Kind: "scheduled_start"}), id, detail, false, true)
}

// launch starts task id. automatic: the release runner's policy recheck
// (RequireAuto). unattended: no person asked, so the work's stored
// authorizer is checked and pinned (#899); a denial pauses its automation.
func (s *Service) launch(ctx context.Context, id int64, detail string, automatic, unattended bool) (db.Task, error) {
	unlock := s.lock(id)
	defer unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
	defer cancel()
	t, e := s.store.GetTask(ctx, id)
	if e != nil {
		return t, e
	}
	if t.State == db.StateLaunching {
		a, e := s.store.Attempt(ctx, id, t.LaunchAttempt)
		if e != nil {
			return t, e
		}
		// Only the initiator's own request (or background
		// reconciliation) resumes a launch; another caller never forces it.
		if ok, e := s.store.ResumeAllowed(ctx, a); e != nil {
			return t, e
		} else if !ok {
			return t, &db.ConflictError{Code: "launch_in_progress", Msg: "This task is already launching. Wait for the launch to finish."}
		}
		return s.resume(ctx, t, a)
	}
	// Start authorization before any inventory or adapter call (#898,
	// #899 for unattended starts).
	if unattended {
		if e := s.store.AutomationDecision(ctx, id, s.StartAccess); e != nil {
			return t, s.automationDenied(ctx, id, e)
		}
	} else if e := s.store.StartDecision(ctx, id, s.StartAccess); e != nil {
		return t, e
	}
	if t.WorkspacePin == nil {
		return t, db.DestinationRequired()
	}
	if !t.ConnectionActive {
		return t, db.DestinationUnavailable()
	}
	a, e := s.conns.Adapter(t.Connection())
	if e != nil {
		return t, e
	}
	if h := a.Health(ctx); !h.Available {
		return t, &db.ConflictError{Code: "connection_unavailable", Msg: h.Reason}
	}
	d, _ := s.conns.Descriptor(t.HarnessKind())
	correlated := d.Launch == harness.LaunchCorrelated
	if _, ok := execution.As[execution.Correlator](a); correlated && !ok {
		return t, db.Conflict("Launch unavailable: this harness cannot reconcile a launch it does not reserve.")
	}
	if _, _, e = s.workspaces.RefreshInventory(ctx, t.Connection()); e != nil {
		var failed *db.HarnessError
		if errors.As(e, &failed) {
			return t, &db.ConflictError{Code: "connection_unavailable", Msg: "Cannot verify the workspace. Check its connection in Settings."}
		}
		return t, e
	}
	config := t.ExecutionConfig
	if config == nil {
		return t, db.Invalid("executionConfig is required for this harness")
	}
	pin := *t.WorkspacePin
	if _, e := s.store.ResolveDestination(ctx, t.Connection(), t.WorkspaceID); e != nil {
		return t, e
	}
	var features execution.Capabilities
	if scoped, ok := execution.As[execution.WorkspaceFeatures](a); ok {
		features, e = scoped.FeaturesForWorkspace(ctx, pin.ExternalID, pin.Root)
	} else {
		features, e = a.Features(ctx)
	}
	if e != nil {
		return t, harnessErr(e)
	}
	// Tasks planned offline may have never had their selection checked.
	if config.Model != "" || config.Mode != "" || config.Permission != "" || len(config.Options) > 0 {
		if invalid := features.ValidateConfig(*config); invalid != nil {
			return t, db.Invalid("%s", invalid)
		}
	}
	if op := features.Operations[execution.OpLaunch]; !op.Available {
		return t, &db.ConflictError{Code: "operation_unavailable", Msg: "Launch unavailable: " + op.Reason}
	}
	claim, e := s.claim(ctx, db.Transition{TaskID: id, From: []db.TaskState{db.StateBacklog, db.StateFailed, db.StateInterrupted, db.StateCancelled}, To: db.StateLaunching, Detail: detail, BeginAttempt: true, RequireAuto: automatic,
		Automation: unattended, LaunchCheck: &db.LaunchCheck{ConnectionID: t.Connection(), WorkspacePin: pin, Config: config}})
	if e != nil {
		if unattended {
			e = s.automationDenied(ctx, id, e)
		}
		return t, e
	}
	if !claim.Changed {
		return t, db.Conflict("task is %s; cannot start", claim.From)
	}
	t, e = s.store.GetTask(ctx, id)
	if e != nil {
		return t, e
	}
	// Until the immutable intent is saved, no adapter effect is allowed.
	prepared := false
	defer func() {
		if !prepared {
			if att, err := s.store.Attempt(ctx, id, t.LaunchAttempt); err == nil && att.Intent == nil && att.Phase == "prepared" {
				_ = s.store.RejectAttempt(ctx, att, "Launch preparation failed before dispatch. Review the error and start again.")
			}
		}
	}()
	dest, e := s.store.LaunchDestination(ctx, id, t.LaunchAttempt)
	if e != nil {
		return t, e
	}
	handoff, e := s.prepareHandoff(ctx, t)
	if e != nil {
		return t, e
	}
	journal, e := s.store.JournalLaunchContext(ctx, t, journalInstructions(t, s.attribution(t.HarnessKind()), s.httpAPI(t.Connection()), s.cliOn(s.store.ConnectionMachine(t.Connection()))))
	if e != nil {
		return t, e
	}
	prompt := launchPrompt(t)
	if handoff != "" {
		prompt += "\n\n" + handoff
	}
	prompt += "\n\n" + journal
	images, e := s.store.TaskAttachments(ctx, id)
	if e != nil {
		return t, e
	}
	in := execution.Intent{RequestID: claim.RequestID, ConnectionID: t.Connection(), Project: dest.ExternalProjectID, Directory: dest.Workspace, Title: sessionTitle(t), Prompt: prompt, Config: *config, Images: []execution.Image{}}
	if correlated {
		in.Marker = execution.LaunchMarker(claim.RequestID)
		in.Prompt += "\n\n" + in.Marker
	}
	for _, img := range images {
		in.Images = append(in.Images, execution.Image{Name: img.Name, MimeType: img.MimeType, Data: img.Data})
	}
	if e = s.store.PrepareAttempt(ctx, id, t.LaunchAttempt, in); e != nil {
		return t, e
	}
	prepared = true
	attempt, e := s.store.Attempt(ctx, id, t.LaunchAttempt)
	if e != nil {
		return t, e
	}
	t, e = s.resume(ctx, t, attempt)
	if unattended {
		// Access lost before dispatch returned it to backlog: pause it.
		e = s.automationDenied(ctx, id, e)
	}
	return t, e
}

// ReconcileLaunch resumes a launching task when its retry is due.
func (s *Service) ReconcileLaunch(ctx context.Context, task db.Task) error {
	unlock := s.lock(task.ID)
	a, err := s.store.Attempt(ctx, task.ID, task.LaunchAttempt)
	if err == nil && (a.RetryAt == nil || !time.Now().Before(*a.RetryAt)) {
		_, err = s.resume(ctx, task, a)
	}
	unlock()
	return err
}

func (s *Service) resume(ctx context.Context, t db.Task, attempt db.Attempt) (db.Task, error) {
	if attempt.Phase == "confirmed" || attempt.Phase == "rejected" {
		return s.store.GetTask(ctx, t.ID)
	}
	if attempt.Intent == nil && attempt.Phase == "prepared" {
		if e := s.store.RejectAttempt(ctx, attempt, "Launch preparation was interrupted before dispatch. Review the task and start again."); e != nil {
			return t, e
		}
		return s.store.GetTask(ctx, t.ID)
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
	if !s.store.ConnectionActive(attempt.Intent.ConnectionID) {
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
	if e = s.putObservation(record, o); e == nil {
		e = s.store.FinishAttempt(record, attempt, o, false)
	}
	if e != nil {
		if err := s.store.Unconfirmed(record, attempt, e, db.Observed(o)); err != nil {
			return t, errors.Join(e, err)
		}
		return t, e
	}
	if s.OnTransition != nil {
		s.OnTransition(record, workevent.TaskChange{TaskID: t.ID, From: db.StateLaunching, To: db.TaskState(o.State),
			Detail: "execution confirmed", Attribution: db.WorkAttribution(db.AttemptOutcome(record, attempt, &o.Session))})
	}
	return s.store.GetTask(record, t.ID)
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
