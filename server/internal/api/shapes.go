package api

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type taskJSON struct {
	ReviewID string `json:"reviewId,omitempty"`
	// CommandID marks an elevated command that waits for this person.
	CommandID string          `json:"commandId,omitempty"`
	Links     execution.Links `json:"links"`
	db.Task
	// StageLink opens the task in Stage (docs/api.md "Stage links"); omitted
	// in task lists.
	StageLink string `json:"stageLink,omitempty"`
	// Result: the task's newest published result (Teams v1, #901), for
	// everyone who sees the task; omitted when none.
	// Published is not accepted: acceptances carry what was accepted.
	Result *db.PublishedResult `json:"result,omitempty"`
	// Work: the task's recorded work details (ADR 0039), on task detail and
	// a tree's members; omitted when none and in task lists.
	Work *db.WorkDetails `json:"work,omitempty"`
	// LiveAccess: what the request's viewer may do with the current
	// attempt's live session (Teams v1, #908); omitted where no live
	// projection applies (personal mode).
	LiveAccess *liveAccessJSON `json:"liveAccess,omitempty"`
}

// liveAccessJSON is a viewer's live session rights on a task's current
// attempt (#900, #908): read it, and interact with it in person. Both are
// false before launch, for an attempt without a trustworthy initiator and
// for everyone but that initiator.
type liveAccessJSON struct {
	Read     bool `json:"read"`
	Interact bool `json:"interact"`
}

// liveAccess decides t's current attempt (before redactLive) for ctx's
// viewer under view; nil when view restricts nothing.
func liveAccess(ctx context.Context, t db.Task, view *db.LiveProjection) *liveAccessJSON {
	if !view.Restricted() {
		return nil
	}
	read := t.LaunchAttempt > 0 && view.Attempt(t.ID, t.LaunchAttempt) && (t.Session == nil || view.Ref(t.Session))
	v, ok := db.WorkViewerFrom(ctx)
	person := ok && !v.Agent && !v.System && v.AccountID != 0
	return &liveAccessJSON{Read: read, Interact: read && person}
}

// acceptanceJSON is an accepted result with its shared result (Teams v1,
// #901: the publication it pinned, or its verified snapshot fields).
type acceptanceJSON struct {
	db.Acceptance
	Result *db.PublishedResult `json:"result,omitempty"`
}

// acceptances shapes as for ctx's request: each carries its shared
// result, and an accepted result whose live session view may not
// read is projected like a published result (#900, #901).
func (s *server) acceptances(as []db.Acceptance, view *db.LiveProjection) []acceptanceJSON {
	out := make([]acceptanceJSON, len(as))
	for i, a := range as {
		if view.Restricted() && view.HidesLaunched(a.Evidence.Session) {
			a = redactEvidence(a)
		}
		out[i] = acceptanceJSON{Acceptance: a, Result: db.SharedResult(as[i])}
	}
	return out
}

// results are the newest published results of ts; a failed read leaves
// them absent.
func (s *server) results(ctx context.Context, ts []db.Task) map[int64]*db.PublishedResult {
	if len(ts) == 0 {
		return nil
	}
	ids := make([]int64, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	out, err := s.Store.LatestResults(ctx, ids)
	if err != nil {
		s.log.Warn("published results", "err", err)
		return nil
	}
	return out
}

type taskDetailJSON struct {
	FinalReply *execution.Reply `json:"finalReply,omitempty"`
	Usage      *execution.Usage `json:"usage,omitempty"` // the current session's, when its harness reports one
	// SessionPush: the current session's pushed data changes (native queue,
	// usage); omitted when its harness has pushed none.
	SessionPush *sessionPushJSON `json:"sessionPush,omitempty"`
	Facts       []execution.Fact `json:"facts,omitempty"`
	// SessionOperations: the current session's own availability of the
	// message operations (execution.SessionOps) its harness reports, which
	// narrows the connection's; omitted when it reports none.
	SessionOperations map[execution.Op]execution.Availability `json:"sessionOperations,omitempty"`
	Sessions          []taskSessionJSON                       `json:"sessions"`
	// Reported: where the current session's harness says it works and the
	// settings it reports (its observation); omitted when it reports none.
	Reported    *reportedJSON    `json:"reported,omitempty"`
	Acceptances []acceptanceJSON `json:"acceptances"`
	taskJSON
	Events []db.TaskEvent `json:"events"`
	// Tree: the task's tree (null outside one).
	Tree *treeDetailJSON `json:"tree"`
	// CurrentHandoffs: what the current launch attempt appended, one per
	// need (empty when none).
	CurrentHandoffs []db.Handoff `json:"currentHandoffs"`
	// AgentInbox: questions and messages between the agent and the user
	// under the agent claim agentRun shows (null without one).
	AgentInbox *db.AgentInbox `json:"agentInbox"`
	// Brief: the pickup brief (GET /api/tasks/:id?brief=1, Full brief);
	// omitted otherwise.
	Brief *string `json:"brief,omitempty"`
}

// sessionPushJSON tells a reader of on-demand session data when to re-read.
// ChangedAt: the latest pushed change. Live: the connection's event stream
// has no current error, so a reader may rely on ChangedAt and poll slowly.
type sessionPushJSON struct {
	ChangedAt time.Time `json:"changedAt"`
	Live      bool      `json:"live"`
}

// reportedJSON is where a session's harness says it works, and its model,
// permission and mode as configuration IDs; "" when it does not say. Facts
// carry the same settings in the harness's words when its adapter sends them.
type reportedJSON struct {
	Branch     string `json:"branch,omitempty"`
	Directory  string `json:"directory,omitempty"`
	Model      string `json:"model,omitempty"`
	Permission string `json:"permission,omitempty"`
	Mode       string `json:"mode,omitempty"`
}

func reported(o execution.Observation) *reportedJSON {
	out := reportedJSON{Branch: o.Branch, Directory: o.Directory, Model: o.Config.Model, Permission: o.Config.Permission, Mode: o.Config.Mode}
	if out == (reportedJSON{}) {
		return nil
	}
	return &out
}

// treeDetailJSON is db.TreeDetail with API task shapes.
type treeDetailJSON struct {
	db.Tree
	db.TreeTimes
	StageLink string         `json:"stageLink"`
	Tasks     []taskJSON     `json:"tasks"`
	Edges     []db.TreeEdge  `json:"edges"`
	Levels    [][]int64      `json:"levels"`
	Events    []db.TaskEvent `json:"events"`
}

func (s *server) treeDetail(ctx context.Context, t db.TreeDetail) treeDetailJSON {
	var c liveRefs
	c.tree(t)
	return s.treeDetailIn(ctx, t, s.liveView(ctx, c))
}

// treeDetailIn shapes t with view's live session decision.
func (s *server) treeDetailIn(ctx context.Context, t db.TreeDetail, view *db.LiveProjection) treeDetailJSON {
	current := map[int64]int{}
	for _, m := range t.Tasks {
		current[m.ID] = m.LaunchAttempt
	}
	members := s.tasksIn(ctx, t.Tasks, view)
	work := s.workDetails(ctx, t.Tasks)
	for i := range members {
		members[i].Work = work[members[i].ID]
	}
	return treeDetailJSON{StageLink: s.stageLink(ctx, "/trees/", t.ID), Tree: t.Tree, TreeTimes: t.TreeTimes, Tasks: members, Edges: t.Edges,
		Levels: t.Levels, Events: redactEvents(t.Events, view, current)}
}

// task shapes t for ctx's request (its work viewer decides live session
// fields, #900).
func (s *server) task(ctx context.Context, t db.Task) taskJSON {
	var c liveRefs
	c.task(t)
	return s.taskIn(ctx, t, s.liveView(ctx, c))
}

// taskIn shapes t with view's live session decision.
func (s *server) taskIn(ctx context.Context, t db.Task, view *db.LiveProjection) taskJSON {
	out := s.taskShape(ctx, t, view)
	out.StageLink = s.stageLink(ctx, "/tasks/", t.ID)
	out.Result = s.results(ctx, []db.Task{t})[t.ID]
	out.Work = s.workDetails(ctx, []db.Task{t})[t.ID]
	return out
}

// workDetails are the work details of ts; a failed read leaves them absent.
func (s *server) workDetails(ctx context.Context, ts []db.Task) map[int64]*db.WorkDetails {
	out, err := s.Store.WorkDetails(ctx, ts)
	if err != nil {
		s.log.Warn("work details", "err", err)
		return nil
	}
	return out
}

// Only the owner sees the navigation hint. The separate owner API
// rechecks transport, permissions, run and target before showing any detail.
func (s *server) reviewID(ctx context.Context, t db.Task, access *liveAccessJSON) string {
	v, ok := db.WorkViewerFrom(ctx)
	if !ok || v.Agent || v.System || access != nil && !access.Interact || t.Session == nil ||
		t.Pause != nil || t.ArchivedAt != nil || t.State != db.StateRunning && t.State != db.StateNeedsInput {
		return ""
	}
	return s.Secrets.ReviewID(t.ID, t.LaunchAttempt)
}

// commandID is reviewID for elevated commands. They also wait while the
// session is idle: its agent may end the turn until the command ended.
func (s *server) commandID(ctx context.Context, t db.Task, access *liveAccessJSON) string {
	v, ok := db.WorkViewerFrom(ctx)
	if !ok || v.Agent || v.System || access != nil && !access.Interact || t.Session == nil || t.ArchivedAt != nil {
		return ""
	}
	return s.Elevated.Marker(t.ID, t.LaunchAttempt)
}

func (s *server) taskShape(ctx context.Context, t db.Task, view *db.LiveProjection) taskJSON {
	s.loadTaskAttempt(ctx, &t)
	access := liveAccess(ctx, t, view)
	redactLive(&t, view)
	t.ExecutionConfig = configForClient(t.ExecutionConfig)
	if t.WorkspacePin != nil {
		t.WorkspaceID = db.WorkspaceID(t.Connection(), t.WorkspacePin.ExternalID, t.WorkspacePin.Root)
	}
	t.MarkClaimStale(s.claimStaleAfter(), time.Now())
	out := taskJSON{Task: t, LiveAccess: access, ReviewID: s.reviewID(ctx, t, access), CommandID: s.commandID(ctx, t, access)}
	if t.Session != nil {
		out.Links = s.sessionLinks(ctx, t.Session.ConnectionID, &t.Session.ExternalSessionID)
	}
	return out
}

// claimStaleAfter is the configured stale time of agent claims (ADR 0025).
func (s *server) claimStaleAfter() time.Duration {
	if s.Engine == nil || s.Engine.Coordinator == nil {
		return 0
	}
	return s.Engine.Coordinator.ClaimStaleAfter
}

func configForClient(config *execution.Config) *execution.Config {
	if config == nil || config.Options != nil {
		return config
	}
	out := *config
	out.Options = []execution.ModelOption{}
	return &out
}

func (s *server) loadTaskAttempt(ctx context.Context, t *db.Task) {
	if a, e := s.Store.Attempt(ctx, t.ID, t.LaunchAttempt); e == nil {
		if a.Session != nil {
			if o, err := s.Store.Observation(ctx, a.Session.SessionRef); err == nil {
				a.Session.Links = &o.Links
			} else if a.Session.Links == nil {
				a.Session.Links = &execution.Links{}
			}
		}
		t.Launch = &a
	}
}

// sessionLinks returns the links from the session's latest stored observation.
func (s *server) sessionLinks(ctx context.Context, id int64, external *string) execution.Links {
	if external == nil {
		return execution.Links{}
	}
	ref := db.SessionRef{ConnectionID: id, ExternalSessionID: *external}
	if o, err := s.Store.Observation(ctx, ref); err == nil {
		return o.Links
	}
	return execution.Links{}
}

func (s *server) tasks(ctx context.Context, ts []db.Task) []taskJSON {
	var c liveRefs
	for _, t := range ts {
		c.task(t)
	}
	return s.tasksIn(ctx, ts, s.liveView(ctx, c))
}

// tasksIn shapes ts with view's live session decision.
func (s *server) tasksIn(ctx context.Context, ts []db.Task, view *db.LiveProjection) []taskJSON {
	out := make([]taskJSON, len(ts))
	results := s.results(ctx, ts)
	for i, t := range ts {
		out[i] = s.taskShape(ctx, t, view)
		out[i].Result = results[t.ID]
	}
	return out
}

// Live session projection (#900, ADR 0033 "Live session"). On a Teams v1
// request a launched attempt's live session content (its session ref and
// links, last word, raw errors, reply, usage, facts and reported
// directory) is shown only to a viewer LiveRead allows: the attempt's
// initiator and the initiator's agents. Everyone who sees the work keeps
// its progress: status, state, activity, run times, counts, start
// eligibility, needs and claim bookkeeping. Without a restricted viewer
// (personal mode) nothing changes. One response makes one
// decision (liveRefs, then liveView).

// liveRefs collects one response's session refs and attempts.
type liveRefs struct {
	refs     []db.SessionRef
	attempts []store.TaskSessionOwner
}

func (c *liveRefs) ref(r *db.SessionRef) {
	if r != nil {
		c.refs = append(c.refs, *r)
	}
}

func (c *liveRefs) attempt(task int64, n int) {
	if n > 0 {
		c.attempts = append(c.attempts, store.TaskSessionOwner{TaskID: task, Attempt: n})
	}
}

func (c *liveRefs) task(t db.Task) {
	c.ref(t.Session)
	c.ref(t.OriginSession)
	c.attempt(t.ID, t.LaunchAttempt)
	if r := t.AgentRun; r != nil {
		c.ref(r.Session)
		for _, cs := range r.Sessions {
			c.ref(cs.Session)
		}
	}
}

func (c *liveRefs) events(es []db.TaskEvent) {
	for _, e := range es {
		if e.Cause != nil {
			c.ref(e.Cause.Session)
			c.attempt(eventAttempt(e))
		}
	}
}

func (c *liveRefs) tree(t db.TreeDetail) {
	for _, m := range t.Tasks {
		c.task(m)
	}
	c.events(t.Events)
}

// liveView decides c for ctx's request; a failed decision hides
// everything.
func (s *server) liveView(ctx context.Context, c liveRefs) *db.LiveProjection {
	view, err := s.Store.LiveProjectionFor(ctx, c.refs, c.attempts)
	if err != nil {
		s.log.Warn("live session projection", "err", err)
		return db.ClosedLiveProjection()
	}
	return view
}

// liveHidden reports whether t (its attempt loaded) has a launched attempt,
// a session or an attempt row, whose live session view may not read.
func liveHidden(t db.Task, view *db.LiveProjection) bool {
	if !view.Restricted() || (t.Session == nil && t.Launch == nil) {
		return false
	}
	return !view.Attempt(t.ID, t.LaunchAttempt) || (t.Session != nil && !view.Ref(t.Session))
}

// redactLive clears what view may not read of t (its attempt loaded): an
// origin session, claim sessions that are a launched attempt's session,
// and for a hidden current attempt its session, external id, last word,
// raw errors and launch session. Reports whether the current attempt is
// hidden.
func redactLive(t *db.Task, view *db.LiveProjection) bool {
	if !view.Restricted() {
		return false
	}
	if t.OriginSession != nil && !view.Ref(t.OriginSession) {
		t.OriginSession, t.OriginSessionTitle = nil, nil
	}
	if t.AgentRun != nil {
		run := *t.AgentRun
		if view.HidesLaunched(run.Session) {
			run.Session, run.SessionTitle, run.Reporter = nil, nil, nil
		}
		if len(run.Sessions) > 0 {
			run.Sessions = slices.Clone(run.Sessions)
			for i := range run.Sessions {
				if cs := &run.Sessions[i]; view.HidesLaunched(cs.Session) {
					cs.Session, cs.SessionTitle, cs.Reporter = nil, nil, nil
				}
			}
		}
		t.AgentRun = &run
	}
	if !liveHidden(*t, view) {
		return false
	}
	t.Session, t.ExternalSessionID = nil, nil
	t.LastWordPreview, t.LastWordAt, t.LastError = nil, nil, nil
	if t.Launch != nil {
		launch := *t.Launch
		launch.Session, launch.Error = nil, ""
		launch.Cause = withoutCauseSession(launch.Cause)
		t.Launch = &launch
	}
	return true
}

// withoutCauseSession is c without its session.
func withoutCauseSession(c *db.Cause) *db.Cause {
	if c == nil || c.Session == nil {
		return c
	}
	out := *c
	out.Session = nil
	return &out
}

// eventAttempt is the attempt e's cause names on e's task (0: none).
func eventAttempt(e db.TaskEvent) (int64, int) {
	if c := e.Cause; c != nil && (c.TaskID == 0 || c.TaskID == e.TaskID) {
		return e.TaskID, c.Attempt
	}
	return e.TaskID, 0
}

// launchRejected prefixes a rejected launch's event detail; the harness's
// raw rejection follows it.
const launchRejected = "launch rejected before execution"

// redactEvents drops from es what view may not read: a cause session that
// is a launched attempt's session, and the harness's raw rejection in an
// event of an attempt it may not read (the event's attempt, else its
// task's current one in current).
func redactEvents(es []db.TaskEvent, view *db.LiveProjection, current map[int64]int) []db.TaskEvent {
	if !view.Restricted() {
		return es
	}
	out := make([]db.TaskEvent, len(es))
	for i, e := range es {
		task, n := eventAttempt(e)
		if n == 0 {
			n = current[task]
		}
		if e.Cause != nil && view.HidesLaunched(e.Cause.Session) {
			e.Cause = withoutCauseSession(e.Cause)
		}
		if strings.HasPrefix(e.Detail, launchRejected+":") && !view.Attempt(task, n) {
			e.Detail = launchRejected
		}
		out[i] = e
	}
	return out
}

// redactEvidence is accepted result a in its wire shape with only what a
// new audience may read (#897, #901): no session, link or external id,
// worktree path, branch, run or item ids, observed reply, observation
// times or reporter. A reported summary, PR, commit and links stay as the
// shared result has them (sanitized, db.SharedResult).
func redactEvidence(a db.Acceptance) db.Acceptance {
	shared := db.SharedResult(a)
	if shared == nil {
		shared = &db.PublishedResult{}
	}
	e := a.Evidence
	e.Session, e.ExternalSessionID, e.SessionLink, e.WorktreePath, e.Branch = nil, nil, nil, nil, nil
	e.RunID, e.ReplyRunID, e.ReplyItemID, e.ReplyAt, e.ObservedAt = nil, nil, nil, nil, nil
	e.ExecutionState = ""
	e.Reply, e.ReplyTruncated = nil, false
	if e.ReportedBy != nil {
		e.Reply = shared.Summary
	}
	if e.Reply == nil {
		e.ReportedBy = nil
	}
	e.PRURL, e.Commit, e.Links, e.Reporter = shared.PRURL, shared.Commit, shared.Links, nil
	a.Evidence = e
	a.Cause = withoutCauseSession(a.Cause)
	return a
}
