package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
)

// listTrees: GET /api/trees?status=&all=1&completedFrom=&completedBefore=
// &project=&limit=&cursor=&sort= (docs/api.md "Trees"): status active
// (default; plus open trees completed since completedFrom) | done | archived
// | closed | completed | all; all=1 is status=all. With limit, one page and
// its nextCursor and total.
func (s *server) listTrees(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var f db.TreeFilter
	var err error
	switch v := strings.TrimSpace(q.Get("all")); v {
	case "", "0", "false":
	case "1", "true":
		f.View = db.TreeViewAll
	default:
		return db.Invalid("invalid all %q (want 1|0)", v)
	}
	if v := strings.TrimSpace(q.Get("status")); v != "" {
		if err := validEnum("status", v, db.TreeViews); err != nil {
			return err
		}
		f.View = db.TreeView(v)
	}
	if f.CompletedFrom, err = queryCompletedFrom(q); err != nil {
		return err
	}
	if f.ProjectID, err = s.projectFilter(r, "project"); err != nil {
		return err
	}
	if f.CompletedBefore, err = queryTime(q, "completedBefore", time.UTC); err != nil {
		return err
	}
	limit, cursor, err := queryPage(q, &f.Sort)
	if err != nil {
		return err
	}
	if limit == 0 {
		if f.Sort != "" && f.Sort != db.SortCreated {
			return db.Invalid("sort needs limit")
		}
		trees, err := s.Store.ListTrees(r.Context(), f)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"trees": trees})
		return nil
	}
	page, err := s.Store.ListTreePage(r.Context(), f, cursor, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"trees": page.Trees, "nextCursor": page.NextCursor, "total": page.Total})
	return nil
}

// createTree: POST /api/trees {title, runBy?, review?, tasks: [{taskId, needs?}]}.
func (s *server) createTree(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Title  string          `json:"title"`
		RunBy  *db.RunBy       `json:"runBy"`
		Review *db.Review      `json:"review"`
		Tasks  []db.TreeMember `json:"tasks"`
		// Visibility (Teams servers): visibilityField.
		Visibility json.RawMessage `json:"visibility"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	in := db.NewTree{Title: strings.TrimSpace(req.Title), RunBy: db.RunByStage, Review: db.ReviewOptional, Tasks: req.Tasks}
	var err error
	if in.Visibility, err = s.visibilityField(req.Visibility); err != nil {
		return err
	}
	if in.Title == "" {
		return db.Invalid("title is required")
	}
	if req.RunBy != nil {
		if !req.RunBy.Valid() {
			return db.Invalid("invalid runBy %q (want stage|agent)", *req.RunBy)
		}
		in.RunBy = *req.RunBy
	}
	if req.Review != nil {
		if !req.Review.Valid() {
			return db.Invalid("invalid review %q (want optional|required)", *req.Review)
		}
		in.Review = *req.Review
	}
	tree, err := s.Store.CreateTree(r.Context(), in)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusCreated, s.treeDetail(r.Context(), tree))
	return nil
}

func (s *server) getTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	brief, err := briefQuery(r)
	if err != nil {
		return err
	}
	if !brief {
		return s.writeTree(w, r, http.StatusOK, id)
	}
	tree, err := s.Store.GetTree(r.Context(), id)
	if err != nil {
		return err
	}
	return s.writeTreeBrief(w, r, http.StatusOK, tree, true)
}

// writeTree writes tree id's detail.
func (s *server) writeTree(w http.ResponseWriter, r *http.Request, status int, id int64) error {
	tree, err := s.Store.GetTree(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, status, s.treeDetail(r.Context(), tree))
	return nil
}

// updateTree: PATCH /api/trees/{id} {title?, runBy?, review?}. Outcomes and
// archive have their own routes (ADR 0031).
func (s *server) updateTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var body struct {
		db.TreePatch
		Status json.RawMessage `json:"status"`
	}
	if err := decode(r, &body); err != nil {
		return err
	}
	if body.Status != nil {
		return db.Invalid("status was removed: POST /api/trees/{id}/complete, close, reopen, archive or unarchive")
	}
	p := body.TreePatch
	if err := requiredText("title", &p.Title); err != nil {
		return err
	}
	if p.RunBy.Set && (p.RunBy.Null || !p.RunBy.V.Valid()) {
		return db.Invalid("runBy must be stage or agent")
	}
	if p.Review.Set && (p.Review.Null || !p.Review.V.Valid()) {
		return db.Invalid("review must be optional or required")
	}
	if _, err := s.Store.UpdateTree(r.Context(), id, p); err != nil {
		return err
	}
	s.treeChanged()
	return s.writeTree(w, r, http.StatusOK, id)
}

// deleteTree: DELETE /api/trees/{id} deletes an unstarted tree and its
// tasks (409 once a member started: archive it).
func (s *server) deleteTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DeleteTree(r.Context(), id); err != nil {
		return err
	}
	s.treeChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// dissolveTree: POST /api/trees/{id}/dissolve archives the tree; its tasks
// stay (standalone), their needs go.
func (s *server) dissolveTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.DissolveTree(r.Context(), id); err != nil {
		return err
	}
	s.treeChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// completeTree, closeTree: POST /api/trees/{id}/complete|close {requestId?,
// reason?} finish the tree; members neither completed nor closed are closed
// with it (ADR 0031). 200 TreeDetail.
func (s *server) completeTree(w http.ResponseWriter, r *http.Request) error {
	return s.finishTree(w, r, db.TreeCompleted)
}

func (s *server) closeTree(w http.ResponseWriter, r *http.Request) error {
	return s.finishTree(w, r, db.TreeClosed)
}

func (s *server) finishTree(w http.ResponseWriter, r *http.Request, status db.TreeStatus) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in db.FinishRequest
	if err := decodeStrict(r, &in); err != nil {
		return err
	}
	if _, err := s.Store.FinishTree(r.Context(), id, status, in); err != nil {
		return err
	}
	s.treeChanged()
	return s.writeTree(w, r, http.StatusOK, id)
}

// reopenTree: POST /api/trees/{id}/reopen reopens a finished tree and the
// members closed with it. 200 TreeDetail.
func (s *server) reopenTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := decodeStrict(r, &struct{}{}); err != nil {
		return err
	}
	if _, err := s.Store.ReopenTree(r.Context(), id); err != nil {
		return err
	}
	s.treeChanged()
	return s.writeTree(w, r, http.StatusOK, id)
}

// archiveTree, unarchiveTree: POST /api/trees/{id}/archive|unarchive set the
// archive flag. 200 TreeDetail.
func (s *server) archiveTree(w http.ResponseWriter, r *http.Request) error {
	return s.setTreeArchived(w, r, true)
}

func (s *server) unarchiveTree(w http.ResponseWriter, r *http.Request) error {
	return s.setTreeArchived(w, r, false)
}

func (s *server) setTreeArchived(w http.ResponseWriter, r *http.Request, archived bool) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := decodeStrict(r, &struct{}{}); err != nil {
		return err
	}
	if _, err := s.Store.SetTreeArchived(r.Context(), id, archived); err != nil {
		return err
	}
	s.treeChanged()
	return s.writeTree(w, r, http.StatusOK, id)
}

// addToTree: POST /api/trees/{id}/tasks {taskId, needs?} (needs omitted =
// keep the task's needs).
func (s *server) addToTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		TaskID *int64   `json:"taskId"`
		Needs  *[]int64 `json:"needs"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	if req.TaskID == nil {
		return db.Invalid("taskId is required")
	}
	var needs []int64
	if req.Needs != nil {
		needs = append([]int64{}, *req.Needs...)
	}
	tree, err := s.Store.AddToTree(r.Context(), id, *req.TaskID, needs)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, s.treeDetail(r.Context(), tree))
	return nil
}

// removeFromTree: DELETE /api/trees/{id}/tasks/{taskId} splices the task out.
func (s *server) removeFromTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	taskID, err := strconv.ParseInt(r.PathValue("taskId"), 10, 64)
	if err != nil || taskID <= 0 {
		return db.Invalid("invalid taskId %q", r.PathValue("taskId"))
	}
	if err := s.Store.RemoveFromTree(r.Context(), id, taskID); err != nil {
		return err
	}
	s.treeChanged()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type treeStartError struct {
	TaskID int64  `json:"taskId"`
	Error  string `json:"error"`
	Code   string `json:"code,omitempty"`
}

// startTree: POST /api/trees/{id}/start starts every ready member ("Start
// ready") -> {started: Task[], errors: [{taskId, error, code?}]}. Started
// members are claimed (launching); the server sends them after the response.
// Body {taskIds?: number[]} starts only those members.
func (s *server) startTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		TaskIDs *[]int64 `json:"taskIds"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	ids, err := s.Store.StartableInTree(ctx, id)
	if err != nil {
		return err
	}
	started, failed := []taskJSON{}, []treeStartError{}
	if req.TaskIDs != nil {
		ready := ids
		ids = nil
		for _, taskID := range slices.Compact(slices.Sorted(slices.Values(*req.TaskIDs))) {
			if slices.Contains(ready, taskID) {
				ids = append(ids, taskID)
			} else {
				failed = append(failed, treeStartError{TaskID: taskID, Error: "This task is not ready to start in this tree."})
			}
		}
	}
	for _, res := range s.Engine.Coordinator.StartTasks(ctx, ids) {
		if res.Err != nil {
			failed = append(failed, treeStartError{TaskID: res.TaskID, Error: res.Err.Error(), Code: startErrorCode(res.Err)})
			continue
		}
		started = append(started, s.task(ctx, res.Task))
	}
	writeJSON(w, http.StatusOK, map[string]any{"started": started, "errors": failed})
	return nil
}

// treeMembers answers a tree pause or resume: the tree, the members it paused
// or resumed (tasks) and the ones that failed.
func (s *server) treeMembers(w http.ResponseWriter, r *http.Request, id int64, results []coordinator.MemberResult) error {
	ctx := r.Context()
	tasks, failed := []taskJSON{}, []treeStartError{}
	for _, res := range results {
		if res.Err != nil {
			failed = append(failed, treeStartError{TaskID: res.Task.ID, Error: res.Err.Error(), Code: startErrorCode(res.Err)})
			continue
		}
		tasks = append(tasks, s.task(ctx, res.Task))
	}
	tree, err := s.Store.GetTree(ctx, id)
	if err != nil {
		return err
	}
	s.treeChanged()
	writeJSON(w, http.StatusOK, map[string]any{"tree": tree.Tree, "tasks": tasks, "errors": failed})
	return nil
}

// pauseTree is POST /api/trees/{id}/pause {running?: "finish" | "now"}:
// nothing new of the tree starts; running members finish, or are paused now.
func (s *server) pauseTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		Running string `json:"running"`
	}
	if err := decodeOptional(r, &req); err != nil {
		return err
	}
	if req.Running != "" && req.Running != "finish" && req.Running != "now" {
		return db.Invalid(`running must be "finish" or "now"`)
	}
	results, err := s.Engine.Coordinator.PauseTree(r.Context(), id, req.Running == "now")
	if err != nil {
		return err
	}
	return s.treeMembers(w, r, id, results)
}

// resumeTree is POST /api/trees/{id}/resume: the tree starts work again and
// the members its pause stopped continue.
func (s *server) resumeTree(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	results, err := s.Engine.Coordinator.ResumeTree(r.Context(), id)
	if err != nil {
		return err
	}
	return s.treeMembers(w, r, id, results)
}

// startErrorCode is the code POST /api/tasks/{id}/start answers err with.
func startErrorCode(err error) string {
	var denied *db.ForbiddenError
	var conflict *db.ConflictError
	switch {
	case errors.As(err, &denied):
		return denied.Code
	case errors.As(err, &conflict):
		return conflict.Code
	}
	return ""
}
