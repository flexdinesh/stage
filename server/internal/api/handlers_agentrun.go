package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Agent-run tasks and trees (ADR 0016, docs/api.md "Agent-run tasks").

// claimJSON is a claim's response: the task and the brief to work from.
type claimJSON struct {
	Task    taskJSON `json:"task"`
	Brief   string   `json:"brief"`
	Created bool     `json:"created"`
}

// claimReq is a claim's optional body.
type claimReq struct {
	// Exclusive (default true): hold the task for the caller's session.
	Exclusive *bool `json:"exclusive"`
	// Reporter: who the caller says it is (label, harness, url).
	Reporter *db.Reporter `json:"reporter"`
}

// claimTask: POST /api/tasks/{id}/claim [{exclusive?, reporter?}]. 201 when this call
// claimed it, 200 for an existing claim the caller may share or holds.
func (s *server) claimTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req claimReq
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	task, brief, created, err := s.Engine.Coordinator.ClaimTask(r.Context(), id, db.ClaimOptions{Exclusive: exclusiveOr(req.Exclusive), Reporter: req.Reporter})
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		s.treeChanged()
	}
	writeJSON(w, status, claimJSON{Task: s.task(r.Context(), task), Brief: brief, Created: created})
	return nil
}

// exclusiveOr: claims are exclusive unless the caller asks to share
// (ADR 0025).
func exclusiveOr(v *bool) bool { return v == nil || *v }

// decodeOptional decodes a strict JSON body when one is sent; an empty body
// keeps v's zero value.
func decodeOptional(r *http.Request, v any) error {
	body, err := rawBody(r)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	return db.DecodeStrict(body, v)
}

// readyScope is the scope a ready-work read or task_claim_next used: the project
// and tree it filtered on, and where the project came from (project: the
// request; tree: a tree alone, any project; session: the caller session's
// project; all: every project).
type readyScope struct {
	ProjectID *int64 `json:"projectId"`
	TreeID    *int64 `json:"treeId"`
	Source    string `json:"source"`
}

// readyProject is a scope's project: an id or "all".
type readyProject struct {
	all bool
	id  *int64
}

func (p *readyProject) UnmarshalJSON(b []byte) error {
	var all string
	if err := json.Unmarshal(b, &all); err == nil {
		if all != "all" {
			return db.Invalid("project must be a project id or \"all\"")
		}
		p.all = true
		return nil
	}
	var id int64
	if err := json.Unmarshal(b, &id); err != nil {
		return db.Invalid("project must be a project id or \"all\"")
	}
	p.id = &id
	return nil
}

func parseReadyProject(v string) (readyProject, error) {
	v = strings.TrimSpace(v)
	switch v {
	case "":
		return readyProject{}, nil
	case "all":
		return readyProject{all: true}, nil
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return readyProject{}, db.Invalid("project must be a project id or \"all\"")
	}
	return readyProject{id: &id}, nil
}

// errProjectRequired: no scope for ready work (ADR 0025).
func errProjectRequired(why string) error {
	msg := "No project for this caller: pass project (an id, or \"all\" for every project) or treeId (stage next --project P | --all | --tree ID)."
	if why != "" {
		msg += " " + why
	}
	return &db.InvalidError{Code: "project_required", Msg: msg}
}

// readyFilter resolves the scope of ready work: the request's project, else
// a tree alone, else the caller session's project (as its context resolves
// it), else 400 project_required.
func (s *server) readyFilter(r *http.Request, project readyProject, treeID *int64) (db.ReadyFilter, readyScope, error) {
	f := db.ReadyFilter{TreeID: treeID}
	scope := readyScope{TreeID: treeID}
	switch {
	case project.all:
		scope.Source = "all"
	case project.id != nil:
		id, err := s.projectID(r.Context(), *project.id)
		if err != nil {
			return f, scope, err
		}
		f.ProjectID, scope.ProjectID, scope.Source = &id, &id, "project"
	case treeID != nil:
		scope.Source = "tree"
	default:
		id, why, err := s.callerProject(r)
		if err != nil {
			return f, scope, err
		}
		if id == nil {
			return f, scope, errProjectRequired(why)
		}
		f.ProjectID, scope.ProjectID, scope.Source = id, id, "session"
	}
	if treeID != nil {
		if _, err := s.Store.GetTree(r.Context(), *treeID); err != nil {
			return f, scope, err
		}
	}
	return f, scope, nil
}

// callerProject is the caller session's project as its context resolves it
// (the task it runs or claimed, else its verified workspace's project); nil
// with the reason when there is none.
func (s *server) callerProject(r *http.Request) (*int64, string, error) {
	ref := db.CallerRef(r.Context())
	if ref == nil {
		return nil, "The request names no caller session.", nil
	}
	ctx := r.Context()
	t, err := s.Store.TaskBySession(ctx, *ref)
	if errors.Is(err, db.ErrNotFound) {
		t, err = s.Store.TaskByClaimSession(ctx, *ref)
	}
	if err == nil {
		return &t.ProjectID, "", nil
	}
	if !errors.Is(err, db.ErrNotFound) {
		return nil, "", err
	}
	_, binding, err := s.sessionWorkspace(ctx, *ref, execution.SessionReadPreview)
	if err != nil {
		return nil, "Your session's project is unknown: " + err.Error() + ".", nil
	}
	p, err := s.Store.SessionProjectPreview(ctx, binding, humanCaller(r))
	if errors.Is(err, db.ErrNotFound) {
		return nil, "No Stage project is recorded for your session's workspace.", nil
	}
	if err != nil {
		return nil, "", err
	}
	return &p.ID, "", nil
}

// readyLimit: ready reads return 20 tasks by default, at most 100.
const (
	readyLimitDefault = 20
	readyLimitMax     = 100
)

// readyTaskJSON is a ready task: the task, when it became ready and, on
// request, the brief to choose and claim it by.
type readyTaskJSON struct {
	taskJSON
	ReadySince time.Time `json:"readySince"`
	Brief      string    `json:"brief,omitempty"`
}

// readySince: when t became ready (its needs completed), else when it
// entered backlog, else its creation.
func readySince(t db.Task) time.Time {
	switch {
	case t.ReadyAt != nil:
		return *t.ReadyAt
	case t.StateSince != nil:
		return *t.StateSince
	}
	return t.CreatedAt
}

// briefQuery reads ?brief: "", 0 or false for none, 1 or true for one.
func briefQuery(r *http.Request) (bool, error) {
	switch r.URL.Query().Get("brief") {
	case "", "0", "false":
		return false, nil
	case "1", "true":
		return true, nil
	}
	return false, db.Invalid("brief must be 1 or true")
}

// readyTasks: GET /api/tasks/ready?project=ID|all&tree=ID&limit=N&brief=1
// lists the work an agent may take, oldest ready first (ADR 0025).
func (s *server) readyTasks(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	project, err := parseReadyProject(q.Get("project"))
	if err != nil {
		return err
	}
	treeID, err := queryInt64(q, "tree")
	if err != nil {
		return err
	}
	limit := readyLimitDefault
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > readyLimitMax {
			return db.Invalid("limit must be 1 to %d", readyLimitMax)
		}
		limit = n
	}
	briefs, err := briefQuery(r)
	if err != nil {
		return err
	}
	f, scope, err := s.readyFilter(r, project, treeID)
	if err != nil {
		return err
	}
	f.Limit = limit
	list, err := s.Store.ReadyTasks(r.Context(), f)
	if err != nil {
		return err
	}
	out := make([]readyTaskJSON, 0, len(list))
	for _, t := range list {
		row := readyTaskJSON{taskJSON: s.task(r.Context(), t), ReadySince: readySince(t)}
		if briefs {
			if row.Brief, err = s.Engine.Coordinator.ReadyBrief(r.Context(), t); err != nil {
				return err
			}
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"scope": scope, "tasks": out})
	return nil
}

// claimNextReq is POST /api/tasks/claim-next.
type claimNextReq struct {
	Project   readyProject `json:"project"`
	TreeID    *int64       `json:"treeId"`
	Exclusive *bool        `json:"exclusive"`
	Reporter  *db.Reporter `json:"reporter"`
}

// claimNextJSON is task_claim_next's response: the claim shape and its scope;
// task null when nothing is ready.
type claimNextJSON struct {
	Task    *taskJSON  `json:"task"`
	Brief   string     `json:"brief"`
	Created bool       `json:"created"`
	Scope   readyScope `json:"scope"`
}

// claimNext: POST /api/tasks/claim-next {project?, treeId?, exclusive?}
// claims the first ready task in scope. 201 with the claim; 200 with task
// null when none is ready.
func (s *server) claimNext(w http.ResponseWriter, r *http.Request) error {
	var req claimNextReq
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	f, scope, err := s.readyFilter(r, req.Project, req.TreeID)
	if err != nil {
		return err
	}
	task, brief, ok, err := s.Engine.Coordinator.ClaimNext(r.Context(), f, db.ClaimOptions{Exclusive: exclusiveOr(req.Exclusive), Reporter: req.Reporter})
	if err != nil {
		return err
	}
	if !ok {
		writeJSON(w, http.StatusOK, claimNextJSON{Scope: scope})
		return nil
	}
	s.treeChanged()
	shaped := s.task(r.Context(), task)
	writeJSON(w, http.StatusCreated, claimNextJSON{Task: &shaped, Brief: brief, Created: true, Scope: scope})
	return nil
}

// reportJSON is a report's response.
type reportJSON struct {
	Task         taskJSON `json:"task"`
	AcceptanceID *int64   `json:"acceptanceId"`
	Replayed     bool     `json:"replayed"`
	// Question: what a needs_input report asked (null otherwise).
	Question *db.AgentQuestion `json:"question"`
	// ReviewRequired: the done report left the task complete for a person to
	// review (ADR 0026); Message says so.
	ReviewRequired bool `json:"reviewRequired"`
	// Superseded: the caller's session belongs to an earlier or discarded
	// attempt; the report only left a note (ADR 0029). Message says so.
	Superseded bool `json:"superseded"`
	// Replaced: the task was completed already; this done report replaced
	// its accepted result (ADR 0030).
	Replaced bool   `json:"replaced,omitempty"`
	Message  string `json:"message,omitempty"`
}

// reportTask: POST /api/tasks/{id}/report {state, summary|reason, branch?,
// worktree?, prUrl?, commit?, links?, reporter?, complete?, requestId}.
func (s *server) reportTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.ReportInput
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	// The wire says completed for a done report (ADR 0031).
	switch in.State {
	case db.StateDone:
		return db.Invalid("state done is now completed")
	case db.ReportCompleted:
		in.State = db.StateDone
	}
	result, err := s.Engine.Coordinator.ReportTask(r.Context(), id, in)
	if err != nil {
		return err
	}
	if !result.Replayed {
		s.treeChanged()
	}
	out := reportJSON{Task: s.task(r.Context(), result.Task), AcceptanceID: result.AcceptanceID, Replayed: result.Replayed, Question: result.Question, ReviewRequired: result.ReviewRequired, Superseded: result.Superseded, Replaced: result.Replaced}
	switch {
	case result.Superseded:
		out.Message = db.SupersededMessage
	case result.ReviewRequired && in.State == db.ReportClosed:
		out.Message = db.CloseReviewMessage
	case result.ReviewRequired:
		out.Message = db.ReviewRequiredMessage
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// notifyReq is POST /api/tasks/{id}/notify.
type notifyReq struct {
	Text      string `json:"text"`
	RequestID string `json:"requestId"`
}

// notifyUser: POST /api/tasks/{id}/notify {text, requestId} tells the user
// something from the agent working on the task, and changes nothing else.
func (s *server) notifyUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req notifyReq
	if err := decodeStrict(r, &req); err != nil {
		return err
	}
	sent, err := s.Engine.Coordinator.NotifyUser(r.Context(), id, req.Text, req.RequestID)
	if err != nil {
		return err
	}
	out := notifyJSON{Notified: sent}
	if !sent {
		out.Message = "The user turned agent messages off. Nothing was sent."
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// notifyJSON is notifyUser's response. Notified false: the user turned agent
// messages off; Message says so.
type notifyJSON struct {
	Notified bool   `json:"notified"`
	Message  string `json:"message,omitempty"`
}

// attachReq is POST /api/tasks/{id}/claim/sessions.
type attachReq struct {
	Reporter *db.Reporter `json:"reporter"`
}

// attachSession: POST /api/tasks/{id}/claim/sessions [{reporter?}] lists
// the caller session, reporter or both on the task's open claim. 200 Task.
func (s *server) attachSession(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req attachReq
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	task, err := s.Engine.Coordinator.AttachSession(r.Context(), id, req.Reporter)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// setWorkDetails: PATCH /api/tasks/{id}/work {pullRequests?: [{url, state?}],
// branch?, commit?, worktree?, links?: [{label, url}], replace?} merges into
// the task's work details, whatever its state (ADR 0039). 200 WorkDetails.
func (s *server) setWorkDetails(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.WorkDetailsInput
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	out, err := s.Store.SetWorkDetails(r.Context(), id, in)
	if err != nil {
		return err
	}
	// Like a note, it keeps an agent claim fresh (ADR 0016).
	if db.WorkAttribution(r.Context()).Actor.Kind == "agent" {
		if err := s.Store.TouchAgentClaim(r.Context(), id); err != nil {
			return err
		}
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, out)
	return nil
}

// releaseTask: POST /api/tasks/{id}/release.
func (s *server) releaseTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	task, err := s.Engine.Coordinator.ReleaseTask(r.Context(), id)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.task(r.Context(), task))
	return nil
}

// discardRunJSON is a discard's response.
type discardRunJSON struct {
	Task     taskJSON `json:"task"`
	Replayed bool     `json:"replayed"`
}

// discardRun: POST /api/tasks/{id}/discard-run {attempt, stop, prompt?}
// (ADR 0029). A session cannot discard its own task's run.
func (s *server) discardRun(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.DiscardRunInput
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	_, own, err := s.callerOwns(r, id)
	if err != nil {
		return err
	}
	if own {
		return selfForbidden{"A session cannot discard its own task's run. The user or another agent does."}
	}
	result, err := s.Engine.Coordinator.DiscardRun(r.Context(), id, in)
	if err != nil {
		return err
	}
	if !result.Replayed {
		s.treeChanged()
	}
	writeJSON(w, http.StatusOK, discardRunJSON{Task: s.task(r.Context(), result.Task), Replayed: result.Replayed})
	return nil
}

// treeBriefJSON is a tree detail with the agent brief.
type treeBriefJSON struct {
	treeDetailJSON
	Brief string `json:"brief"`
}

func (s *server) writeTreeBrief(w http.ResponseWriter, r *http.Request, status int, tree db.TreeDetail, brief bool) error {
	if !brief {
		writeJSON(w, status, s.treeDetail(r.Context(), tree))
		return nil
	}
	text, err := s.Engine.Coordinator.TreeBrief(r.Context(), tree)
	if err != nil {
		return err
	}
	writeJSON(w, status, treeBriefJSON{treeDetailJSON: s.treeDetail(r.Context(), tree), Brief: text})
	return nil
}
