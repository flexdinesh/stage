package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func (s *server) listTasks(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var f db.TaskFilter
	var err error
	if f.ProjectID, err = s.projectFilter(r, "project"); err != nil {
		return err
	}
	if f.ScheduleID, err = queryInt64(q, "schedule"); err != nil {
		return err
	}
	f.States = multi(q, "state")
	for _, st := range f.States {
		if st == "settled" {
			return db.Invalid("state settled was removed in API v9; use state done (completedAt marks acceptance)")
		}
		if err := validEnum("state", st, taskStateStrings()); err != nil {
			return err
		}
	}
	if q.Has("tag") {
		return db.Invalid("tag was removed: tasks have no tags")
	}
	f.Q = strings.TrimSpace(q.Get("q"))
	if q.Has("originThreadId") {
		return db.Invalid("originThreadId was removed in API v6; supply originConnectionId and originSessionId")
	}
	if q.Has("originConnectionId") || q.Has("originSessionId") {
		id, e := queryInt64(q, "originConnectionId")
		if e != nil || id == nil || *id <= 0 || strings.TrimSpace(q.Get("originSessionId")) == "" {
			return db.Invalid("supply originConnectionId and originSessionId together")
		}
		f.OriginSession = &db.SessionRef{ConnectionID: *id, ExternalSessionID: q.Get("originSessionId")}
	}
	if f.From, err = queryTime(q, "from", time.UTC); err != nil {
		return err
	}
	if f.To, err = queryTime(q, "to", time.UTC); err != nil {
		return err
	}
	if f.CompletedFrom, err = queryCompletedFrom(q); err != nil {
		return err
	}
	if q.Has("closed") {
		return db.Invalid("closed was renamed finished (false|true|all)")
	}
	switch v := strings.TrimSpace(q.Get("finished")); v {
	case "", "false", "true", "all":
		f.Finished = v
	default:
		return db.Invalid("invalid finished %q (want false|true|all)", v)
	}
	switch v := db.Readiness(strings.TrimSpace(q.Get("readiness"))); v {
	case "", db.ReadinessReady, db.ReadinessBlocked:
		f.Readiness = v
	default:
		return db.Invalid("invalid readiness %q (want ready|blocked)", v)
	}
	if f.Completed, err = queryBool(q, "completed"); err != nil {
		return err
	}
	if f.CompletedBefore, err = queryTime(q, "completedBefore", time.UTC); err != nil {
		return err
	}
	switch v := strings.TrimSpace(q.Get("tree")); v {
	case "", "any":
	case "none":
		f.NoTree = true
	default:
		return db.Invalid("invalid tree %q (want any|none)", v)
	}
	limit, cursor, err := queryPage(q, &f.Sort)
	if err != nil {
		return err
	}
	if limit == 0 {
		if f.Sort != "" && f.Sort != db.SortCreated {
			return db.Invalid("sort needs limit")
		}
		ts, err := s.Store.ListTasks(r.Context(), f)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"tasks": s.tasks(r.Context(), ts)})
		return nil
	}
	page, err := s.Store.ListTaskPage(r.Context(), f, cursor, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": s.tasks(r.Context(), page.Tasks), "nextCursor": page.NextCursor, "total": page.Total})
	return nil
}

type createTaskReq struct {
	taskConfigReq
	InitialNote string `json:"initialNote"`
	// Claim: create and claim it for the caller (ADR 0022).
	Claim bool `json:"claim"`
	// Exclusive (with claim, default true): the claim holds the task for
	// the caller's session (ADR 0025).
	Exclusive *bool `json:"exclusive"`
	// Reporter (with claim): who the claimant says it is (ADR 0016
	// "Reporters, sessions and evidence").
	Reporter *db.Reporter `json:"reporter"`
}

type taskConfigReq struct {
	ConnectionID *int64              `json:"connectionId"`
	WorkspaceID  db.Optional[string] `json:"workspaceId"`
	// NeedsSession was removed (ADR 0022); decoded only to explain the 400.
	NeedsSession    json.RawMessage   `json:"needsSession"`
	ExecutionConfig *execution.Config `json:"executionConfig"`
	OriginSession   *db.SessionRef    `json:"originSession"`
	ProjectID       *int64            `json:"projectId"`
	Title           string            `json:"title"`
	Prompt          string            `json:"prompt"`
	TreeID          *int64            `json:"treeId"`
	Needs           []int64           `json:"needs"`
	RunBy           *db.RunBy         `json:"runBy"`
	Review          *db.Review        `json:"review"`
	AttachmentIDs   []int64           `json:"attachmentIds"`
	Start           bool              `json:"start"`
	AutoMachine     bool              `json:"autoMachine"`
	// Visibility (Teams servers): team or private (ADR 0033); see
	// visibilityField.
	Visibility json.RawMessage `json:"visibility"`
}

// visibilityField decodes a create body's visibility: team or private,
// and the private owner is always the caller's own account (an ownerId is
// an unknown field).
func (s *server) visibilityField(raw json.RawMessage) (db.Visibility, error) {
	if raw == nil {
		return "", nil
	}
	var v string
	if err := json.Unmarshal(raw, &v); err != nil || v == "" {
		return "", db.Invalid("invalid visibility (want team|private)")
	}
	return db.ParseVisibility(v)
}

// chooseConnection validates the explicit connection, if any, and resolves
// historical project context. No connection (omitted or null) plans backlog
// with no harness and no workspace (ADR 0019).
func (s *server) chooseConnection(r *http.Request, req *taskConfigReq) error {
	ctx := r.Context()
	none := req.ConnectionID == nil
	if none && req.WorkspaceID.V != "" || !none && *req.ConnectionID <= 0 || req.WorkspaceID.Set && !req.WorkspaceID.Null && req.WorkspaceID.V == "" {
		return db.DestinationRequired()
	}
	if req.ProjectID != nil {
		id, err := s.projectID(ctx, *req.ProjectID)
		if err != nil {
			return err
		}
		req.ProjectID = &id
	}
	if none {
		return nil
	}
	return s.plannedConnection(ctx, *req.ConnectionID)
}

func (req createTaskReq) validate() (db.NewTask, error) {
	in, err := req.taskConfigReq.validate()
	in.InitialNote = req.InitialNote
	if err == nil && req.Exclusive != nil && !req.Claim {
		return in, db.Invalid("exclusive applies to a claim: send it with claim: true")
	}
	if err == nil && req.Reporter != nil && !req.Claim {
		return in, db.Invalid("reporter applies to a claim: send it with claim: true")
	}
	if err == nil && req.Claim && req.Start {
		err = db.Invalid("a claimed task cannot also start: the caller runs it")
	}
	return in, err
}

// validate checks the fields Stage owns; an omitted executionConfig takes
// the connection's Stage defaults at the store (an explicit empty config
// asks for the harness defaults instead). Its adapter validates selections
// (validateWorkspaceSelection).
func (req taskConfigReq) validate() (db.NewTask, error) {
	in := db.NewTask{
		ExecutionConfig: req.ExecutionConfig,
		OriginSession:   req.OriginSession,
		Title:           strings.TrimSpace(req.Title),
		Prompt:          req.Prompt,
		TreeID:          req.TreeID,
		Needs:           req.Needs,
		Review:          req.Review,
		AttachmentIDs:   req.AttachmentIDs,
		AutoMachine:     req.AutoMachine,
	}
	if req.ConnectionID != nil {
		if *req.ConnectionID <= 0 {
			return in, db.Invalid("choose a positive connectionId")
		}
		in.ConnectionID = *req.ConnectionID
	}
	// An omitted executionConfig stays nil here: the store resolves it
	// against the connection's Stage defaults, distinct from an explicit
	// empty config (the harness defaults).
	if in.ConnectionID == 0 && in.ExecutionConfig != nil {
		return in, db.Invalid("executionConfig needs a connectionId")
	}
	if req.RunBy != nil {
		if !req.RunBy.Valid() {
			return in, db.Invalid("invalid runBy %q (want stage|agent)", *req.RunBy)
		}
		in.RunBy = *req.RunBy
	}
	if req.NeedsSession != nil {
		return in, db.Invalid("needsSession was removed in API v9; create and claim your own task (claim: true), then create this one with needs")
	}
	if in.Review != nil && !in.Review.Valid() {
		return in, db.Invalid("invalid review %q (want optional|required)", *in.Review)
	}
	hasNeeds := len(in.Needs) > 0
	if req.Start && hasNeeds {
		return in, db.Invalid("a task with needs cannot also start now (complete its needs in Stage before starting)")
	}
	if err := attachmentIDs(req.AttachmentIDs); err != nil {
		return in, err
	}
	in.WorkspaceID = req.WorkspaceID.V
	in.UnresolvedWorkspace = in.WorkspaceID == ""
	if in.UnresolvedWorkspace && req.Start {
		return in, db.DestinationRequired()
	}
	if req.ProjectID == nil && in.WorkspaceID == "" {
		return in, db.Invalid("projectId is required")
	}
	if req.ProjectID != nil {
		in.ProjectID = *req.ProjectID
	}
	if in.Title == "" {
		return in, db.Invalid("title is required")
	}
	return in, nil
}

func (s *server) createTask(w http.ResponseWriter, r *http.Request) error {
	var req createTaskReq
	if err := decodeConfig(r, &req, true); err != nil {
		return err
	}
	visibility, err := s.visibilityField(req.Visibility)
	if err != nil {
		return err
	}
	if err := s.chooseConnection(r, &req.taskConfigReq); err != nil {
		return err
	}
	in, err := req.validate()
	if err != nil {
		return err
	}
	in.Visibility = visibility
	if err := s.resolveNewTaskDefaults(r.Context(), &in); err != nil {
		return err
	}
	if err := s.validateTaskDestination(r.Context(), in); err != nil {
		return err
	}
	if req.Claim {
		task, brief, err := s.Engine.Coordinator.CreateClaimedTask(r.Context(), in, db.ClaimOptions{Exclusive: exclusiveOr(req.Exclusive), Reporter: req.Reporter})
		if err != nil {
			return err
		}
		s.treeChanged()
		writeJSON(w, http.StatusCreated, claimJSON{Task: s.task(r.Context(), task), Brief: brief, Created: true})
		return nil
	}
	task, err := s.Store.CreateTask(r.Context(), in)
	if err != nil {
		return err
	}
	s.treeChanged()
	if req.Start {
		// Start errors after save: the task stays created (failed + lastError).
		if _, err := s.Engine.Coordinator.StartTask(r.Context(), task.ID); err != nil {
			s.log.Warn("start after create", "task", task.ID, "err", err)
			if noteErr := s.Store.NoteBlockedLaunch(r.Context(), task.ID, err.Error()); noteErr != nil {
				return noteErr
			}
		}
		if task, err = s.Store.GetTask(r.Context(), task.ID); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusCreated, s.task(r.Context(), task))
	return nil
}

func (s *server) getTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	brief, err := briefQuery(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	task, err := s.Store.GetTask(ctx, id)
	if err != nil {
		return err
	}
	events, err := s.Store.TaskEvents(ctx, id)
	if err != nil {
		return err
	}
	sessions, err := s.Store.TaskSessions(ctx, id)
	if err != nil {
		return err
	}
	acceptances, err := s.Store.Acceptances(ctx, id)
	if err != nil {
		return err
	}
	var tree *db.TreeDetail
	if task.TreeID != nil {
		t, err := s.Store.GetTree(ctx, *task.TreeID)
		if err != nil {
			return err
		}
		tree = &t
	}
	handoffs := []db.Handoff{}
	if task.LaunchAttempt > 0 {
		if handoffs, err = s.Store.GetHandoffs(ctx, id, task.LaunchAttempt); err != nil {
			return err
		}
	}
	// One live session decision covers the whole detail (#900).
	var c liveRefs
	c.task(task)
	c.events(events)
	for _, session := range sessions {
		c.ref(&session.Session)
		c.attempt(id, session.Attempt)
	}
	for _, a := range acceptances {
		c.ref(a.Evidence.Session)
	}
	for _, h := range handoffs {
		c.ref(h.Session)
	}
	if tree != nil {
		c.tree(*tree)
	}
	view := s.liveView(ctx, c)
	current := task.Session
	s.loadTaskAttempt(ctx, &task)
	access := liveAccess(ctx, task, view)
	hidden := redactLive(&task, view)
	task.ExecutionConfig = configForClient(task.ExecutionConfig)
	task.MarkClaimStale(s.claimStaleAfter(), time.Now())
	out := taskDetailJSON{taskJSON: taskJSON{Task: task, LiveAccess: access, ReviewID: s.reviewID(ctx, task, access), StageLink: s.stageLink(ctx, "/tasks/", id)}, Events: redactEvents(events, view, map[int64]int{id: task.LaunchAttempt}), CurrentHandoffs: handoffs}
	out.Sessions = make([]taskSessionJSON, 0, len(sessions))
	for _, session := range sessions {
		state := taskSessionState(session)
		state.Current = current != nil && *current == state.Session
		readable := view.Attempt(id, session.Attempt) && view.Ref(&session.Session)
		if !readable {
			// Attempt history is progress; its session is the initiator's.
			state.Session, state.Links, state.Title = db.SessionRef{}, nil, ""
			state.CreatedAt, state.ActiveAt = nil, nil
		}
		if view.Restricted() {
			state.Readable = &readable
		}
		out.Sessions = append(out.Sessions, taskSessionJSON{taskSessionStateJSON: state, RecordedAt: session.RecordedAt})
	}
	if view.Restricted() {
		for i := range handoffs {
			if handoffs[i].Session != nil && !view.Ref(handoffs[i].Session) {
				handoffs[i].Session = nil
			}
		}
	}
	if len(handoffs) > 0 {
		// Captured text may predate publications: show each block as
		// rebuilt from its frozen accepted input (#901), never the stored
		// text, and nothing for a block with no input to rebuild it from.
		inputs, err := s.Store.AcceptedLaunchInputs(ctx, id, task.LaunchAttempt)
		var conflict *db.ConflictError
		if errors.As(err, &conflict) {
			// A source outside the task's audience: display rebuilds none.
			inputs, err = nil, nil
		}
		if err != nil {
			return err
		}
		shared := coordinator.ResultHandoffs(inputs)
		for i, h := range handoffs {
			text := ""
			if h.SourceTaskID != nil {
				text = shared[*h.SourceTaskID]
			}
			if h.Text != "" {
				handoffs[i].Text = text
			}
		}
	}
	out.CurrentHandoffs = handoffs
	out.Acceptances = s.acceptances(acceptances, view)
	out.Result = s.results(ctx, []db.Task{task})[task.ID]
	out.Work = s.workDetails(ctx, []db.Task{task})[task.ID]
	if task.Session != nil && !hidden {
		obs, e := s.Store.Observation(ctx, *task.Session)
		if e == nil {
			out.Links, out.FinalReply, out.Usage = obs.Links, boundedTaskReply(obs.Reply), obs.Usage
			if obs.DataChangedAt != nil {
				out.SessionPush = &sessionPushJSON{ChangedAt: *obs.DataChangedAt, Live: s.Engine.Observe.StreamError(obs.Session.ConnectionID) == ""}
			}
			d, _ := s.registry().Lookup(task.HarnessKind())
			out.Facts = d.DisplayFacts(obs.Facts)
			out.SessionOperations = execution.SessionOperations(obs.Operations)
			out.Reported = reported(obs)
		} else if !errors.Is(e, db.ErrNotFound) {
			return e
		}
	}
	if tree != nil {
		shaped := s.treeDetailIn(ctx, *tree, view)
		out.Tree = &shaped
	}
	if out.AgentInbox, err = s.Store.AgentInbox(ctx, task); err != nil {
		return err
	}
	if brief {
		text, err := s.Engine.Coordinator.PickupBrief(ctx, task)
		if err != nil {
			return err
		}
		out.Brief = &text
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *server) updateTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.TaskPatch
	if err := decodeConfig(r, &p, true); err != nil {
		return err
	}
	current, err := s.Store.GetTask(r.Context(), id)
	if err != nil {
		return err
	}
	task, err := s.patchTask(r.Context(), current, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// patchTask validates and applies p to current, the task as read: the
// store refuses it (409) when the task's destination changed since.
func (s *server) patchTask(ctx context.Context, current db.Task, p db.TaskPatch) (db.Task, error) {
	id := current.ID
	p.Validated = true
	p.ValidatedConnection, p.ValidatedProject, p.ValidatedBinding = current.Connection(), current.ProjectID, current.BindingID
	p.ValidatedWorkspace = current.WorkspacePin
	if err := validateConfigPatch(configPatch{
		ProjectID: &p.ProjectID, Title: &p.Title, Prompt: &p.Prompt,
		AttachmentIDs: &p.AttachmentIDs,
	}); err != nil {
		return db.Task{}, err
	}
	original := taskDestination{current.Connection(), current.WorkspaceID}
	if p.RepairFromWorkspaceID.Set {
		if p.ConnectionID.Set || p.ProjectID.Set || p.ExecutionConfig.Set || p.Title.Set || p.Prompt.Set ||
			p.AttachmentIDs.Set || p.AutoMachine.Set || p.RunBy.Set || p.Review.Set || p.BindingID.Set {
			return db.Task{}, db.Invalid("Send only repairFromWorkspaceId and workspaceId to confirm the workspace.")
		}
		if current.State != db.StateBacklog || current.WorkspacePin == nil || current.WorkspaceID == "" ||
			p.RepairFromWorkspaceID.V != current.WorkspaceID || p.WorkspaceID.V == "" {
			return db.Task{}, db.Conflict("The saved workspace changed. Review it again.")
		}
		if err := s.Store.StartDecision(ctx, id, s.Engine.Coordinator.StartAccess); err != nil {
			return db.Task{}, err
		}
		// Validate the reviewed pair on the original connection. A different
		// project group on the replacement must not move this task.
		caps, err := s.capabilities(ctx, original)
		if err != nil {
			return db.Task{}, err
		}
		if caps.ReplacementExternalID == "" || caps.Operations[execution.OpLaunch].Available ||
			p.WorkspaceID.V == current.WorkspaceID || p.WorkspaceID.V != db.WorkspaceID(current.Connection(), caps.ReplacementExternalID, current.WorkspacePin.Root) {
			return db.Task{}, db.Conflict("The replacement workspace changed. Review it again.")
		}
		next, err := s.capabilities(ctx, taskDestination{current.Connection(), p.WorkspaceID.V})
		if err != nil {
			return db.Task{}, err
		}
		if launch := next.Operations[execution.OpLaunch]; !launch.Available {
			return db.Task{}, db.DestinationBlocked(launch.Reason)
		}
		if current.ExecutionConfig != nil {
			if err := next.ValidateConfig(*current.ExecutionConfig); err != nil {
				return db.Task{}, db.Invalid("%s", err)
			}
		}
		if len(current.Attachments) > 0 {
			if err := imagesAvailable(next); err != nil {
				return db.Task{}, err
			}
		}
		p.ProjectID = db.Optional[int64]{Set: true, V: current.ProjectID}
	} else if err := s.validateDestinationPatch(ctx, original, p.ConnectionID, &p.ProjectID, p.WorkspaceID,
		current.ExecutionConfig, p.ExecutionConfig, current.Attachments, p.AttachmentIDs); err != nil {
		return db.Task{}, err
	}
	if p.RunBy.Set && (p.RunBy.Null || !p.RunBy.V.Valid()) {
		return db.Task{}, db.Invalid("runBy must be stage or agent")
	}
	if p.AutoMachine.Null {
		return db.Task{}, db.Invalid("autoMachine must be true or false")
	}
	if p.Review.Set && !p.Review.Null && !p.Review.V.Valid() {
		return db.Task{}, db.Invalid("invalid review %q (want optional|required or null)", p.Review.V)
	}
	task, err := s.Store.UpdateTask(ctx, id, p)
	if err != nil {
		return db.Task{}, err
	}
	// An edit can repair an automatic start: the release runner retries now.
	if p.Review.Set || current.LaunchBlock != nil {
		s.treeChanged()
	}
	// A new title renames the session Stage launched, in the background.
	if p.Title.Set && task.Title != current.Title && task.Session != nil {
		s.Engine.Coordinator.RenameSessionLater(ctx, id)
	}
	return task, nil
}

// configPatch points at the task-config fields shared by task and schedule
// patches.
type configPatch struct {
	ProjectID     *db.Optional[int64]
	Title         *db.Optional[string]
	Prompt        *db.Optional[string]
	AttachmentIDs *db.Optional[[]int64]
}

// validateConfigPatch validates and normalizes the shared config fields.
func validateConfigPatch(c configPatch) error {
	if c.ProjectID.Set && c.ProjectID.Null {
		return db.Invalid("projectId must not be null")
	}
	if err := requiredText("title", c.Title); err != nil {
		return err
	}
	if c.Prompt.Set && (c.Prompt.Null || strings.TrimSpace(c.Prompt.V) == "") {
		return db.Invalid("prompt must be a non-empty string")
	}
	if c.AttachmentIDs.Set {
		if err := attachmentIDs(c.AttachmentIDs.V); err != nil {
			return err
		}
		c.AttachmentIDs.Null = false
	}
	return nil
}

func (s *server) deleteTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteTask(r.Context(), id); err != nil {
		return err
	}
	s.treeChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// archiveTask: POST /api/tasks/{id}/archive; unarchiveTask: .../unarchive.
func (s *server) archiveTask(w http.ResponseWriter, r *http.Request) error {
	return s.setArchived(w, r, true)
}

func (s *server) unarchiveTask(w http.ResponseWriter, r *http.Request) error {
	return s.setArchived(w, r, false)
}

func (s *server) setArchived(w http.ResponseWriter, r *http.Request, archived bool) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, err := s.Store.ArchiveTask(r.Context(), id, archived)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// closeTask: POST /api/tasks/{id}/close {requestId?, reason?} closes the
// task (ADR 0031). 200 {task, held}: held when review required kept an
// agent's close for a person.
func (s *server) closeTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.CloseRequest
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	res, err := s.Store.CloseTask(r.Context(), id, in)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, map[string]any{"task": s.task(r.Context(), res.Task), "held": res.Held})
	return nil
}

func (s *server) startTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, err := s.Engine.Coordinator.StartTask(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// sessionTask loads a task that must have an execution session (409 otherwise).
func (s *server) sessionTask(r *http.Request) (db.Task, error) {
	id, err := pathID(r)
	if err != nil {
		return db.Task{}, err
	}
	task, err := s.Store.GetTask(r.Context(), id)
	if err != nil {
		return db.Task{}, err
	}
	if task.Session == nil {
		return db.Task{}, db.Conflict("task has no execution session")
	}
	return task, nil
}

// stopTask is POST /api/tasks/{id}/stop: interrupt the task's session. On a
// run Stage follows it is the same as pausing now (ADR 0042).
func (s *server) stopTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	out, err := s.Engine.Coordinator.StopTask(r.Context(), id)
	if err != nil {
		return err
	}
	s.writeInterrupted(w, r, out)
	return nil
}

// pauseTask is POST /api/tasks/{id}/pause {when: "turn" | "now"}: pause the
// task's run after the agent's current turn, or interrupt it now.
func (s *server) pauseTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		When db.PauseWhen `json:"when"`
	}
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	out, err := s.Engine.Coordinator.PauseTask(r.Context(), id, req.When, false)
	if err != nil {
		return err
	}
	s.writeInterrupted(w, r, out)
	return nil
}

// resumeTask is POST /api/tasks/{id}/resume: withdraw a requested pause, or
// continue a paused task's session.
func (s *server) resumeTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, err := s.Engine.Coordinator.ResumeTask(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// taskStopJSON is a pause's or stop's answer: the task and, when the stop was
// persisted, its state.
type taskStopJSON struct {
	taskJSON
	Stop *stopJSON `json:"stop,omitempty"`
}

// writeInterrupted answers a pause or stop: 202 while its stop is pending (the
// machine may be offline), else 200.
func (s *server) writeInterrupted(w http.ResponseWriter, r *http.Request, out coordinator.Interrupted) {
	body, status := taskStopJSON{taskJSON: s.task(r.Context(), out.Task)}, http.StatusOK
	if out.Stop != nil {
		body.Stop = runStop(*out.Stop)
		if out.Stop.State == db.StopPending {
			status = http.StatusAccepted
		}
	}
	writeJSON(w, status, body)
}

// touchAndWrite bumps updated_at (re-arms polling), polls the session once so
// a short run is not missed between 5s poller ticks, and writes the task.
func (s *server) touchAndWrite(w http.ResponseWriter, r *http.Request, id int64) error {
	ctx := r.Context()
	if err := s.Store.TouchTask(ctx, id); err != nil {
		return err
	}
	return s.pollAndWrite(w, r, id)
}

func (s *server) pollAndWrite(w http.ResponseWriter, r *http.Request, id int64) error {
	ctx := r.Context()
	task, err := s.Store.GetTask(ctx, id)
	if err != nil {
		return err
	}
	if err := s.Engine.Coordinator.PollTask(ctx, task); err != nil {
		s.log.Warn("poll after session action", "task", id, "err", err)
	} else if task, err = s.Store.GetTask(ctx, id); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

func (s *server) duplicateTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req *struct {
		ConnectionID    *int64              `json:"connectionId"`
		ProjectID       *int64              `json:"projectId"`
		WorkspaceID     db.Optional[string] `json:"workspaceId"`
		ExecutionConfig *execution.Config   `json:"executionConfig"`
		Title           string              `json:"title"`
		Prompt          string              `json:"prompt"`
		AttachmentIDs   []int64             `json:"attachmentIds"`
		AutoMachine     bool                `json:"autoMachine"`
	}
	if r.ContentLength != 0 {
		if err := decodeConfig(r, &req, true); err != nil {
			return err
		}
	}
	var task db.Task
	if req == nil {
		task, err = s.Store.DuplicateTask(r.Context(), id)
	} else {
		if !req.WorkspaceID.Set {
			return db.Invalid("Choose a workspace or send workspaceId: null for backlog.")
		}
		config := taskConfigReq{
			ConnectionID: req.ConnectionID, ProjectID: req.ProjectID, WorkspaceID: req.WorkspaceID,
			ExecutionConfig: req.ExecutionConfig, Title: req.Title, Prompt: req.Prompt, AttachmentIDs: req.AttachmentIDs,
			AutoMachine: req.AutoMachine,
		}
		if err := s.chooseConnection(r, &config); err != nil {
			return err
		}
		in, err := config.validate()
		if err != nil {
			return err
		}
		if err := s.resolveNewTaskDefaults(r.Context(), &in); err != nil {
			return err
		}
		if err := s.validateTaskDestination(r.Context(), in); err != nil {
			return err
		}
		task, err = s.Store.DuplicateTaskWithDraft(r.Context(), id, in)
		if err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, s.task(r.Context(), task))
	return nil
}

// setNeeds: PUT /api/tasks/{id}/needs {needs} replaces the task's needs
// (docs/api.md "Tree rules"); a task outside a tree joins its needs' tree.
func (s *server) setNeeds(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Needs *[]int64 `json:"needs"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Needs == nil {
		return db.Invalid("needs is required (an empty list clears them)")
	}
	needs := *in.Needs
	if needs == nil {
		needs = []int64{}
	}
	task, err := s.Store.SetNeeds(r.Context(), id, needs)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}
