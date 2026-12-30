//go:build postgres

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/jackc/pgx/v5"
)

type tasks struct{ *runner }

func (t *tx) Tasks() store.Tasks { return tasks{t.r} }

// SQL over taskSelect's aliases (t = task, tr = its tree).
const (
	runBySQL = `COALESCE(tr.run_by, t.run_by)`
	// effectiveReviewSQL: the task's review, else its tree's, else optional
	// (ADR 0026).
	effectiveReviewSQL = `COALESCE(t.review, tr.review, 'optional')`
	hasNeedsSQL        = `EXISTS (SELECT 1 FROM task_needs n WHERE n.task_id = t.id)`
	unacceptedNeedSQL  = `EXISTS (SELECT 1 FROM task_needs n JOIN tasks d ON d.id = n.need_id WHERE n.task_id = t.id AND d.acceptance_id IS NULL)`
	// noHarnessSQL: task t names no harness connection; Stage cannot launch
	// it, so a released member reads ready for a person or agent (ADR 0019).
	noHarnessSQL = `t.connection_id IS NULL`
	// readinessSQL: a backlog tree member's readiness, and a standalone
	// backlog task run by agent reads ready (ADR 0025: agents pull it).
	readinessSQL = `CASE WHEN t.state <> 'backlog' OR t.acceptance_id IS NOT NULL OR t.closed_at IS NOT NULL THEN NULL
 WHEN t.tree_id IS NULL THEN CASE WHEN t.run_by = 'agent' AND t.archived_at IS NULL AND t.run_discarded_at IS NULL THEN 'ready' END
 WHEN tr.status <> 'open' OR tr.archived_at IS NOT NULL THEN NULL
 WHEN ` + unacceptedNeedSQL + ` THEN 'blocked'
 WHEN t.run_discarded_at IS NOT NULL THEN NULL
 WHEN (tr.run_by = 'agent' OR NOT ` + hasNeedsSQL + ` OR ` + noHarnessSQL + `) THEN 'ready'
 END`
	// releasedSQL: a backlog task with needs, all accepted, its tree not paused
	// (run by Stage launches it; run by agent reads ready and notifies).
	releasedSQL = `t.state = 'backlog' AND t.acceptance_id IS NULL AND t.closed_at IS NULL AND t.run_discarded_at IS NULL AND tr.status = 'open' AND tr.archived_at IS NULL AND tr.paused_at IS NULL AND ` + hasNeedsSQL + ` AND NOT ` + unacceptedNeedSQL
	// automaticSQL: Stage starts task t on its own: a released member of a
	// tree run by Stage (Launchable) or a scheduled run not launched yet
	// (PendingLaunches, or held from it). Exactly the tasks whose launch block
	// reads show and the sweep keeps.
	automaticSQL = `(` + releasedSQL + ` AND tr.run_by = 'stage' AND t.connection_id IS NOT NULL
 OR NOT ` + shelvedSQL + ` AND (EXISTS (SELECT 1 FROM schedule_runs r WHERE ` + unlaunchedSpawnSQL + `)))`
	// unstartedSQL: task t has no notes or execution history (deletable).
	unstartedSQL = `(t.launch_attempt = 0 AND t.session_id IS NULL AND NOT t.recorded_work)`
)

// shelvedSQL: task t is archived, or its tree tr is completed, closed or
// archived: Stage starts nothing of it and open lists leave it out.
const shelvedSQL = `(t.archived_at IS NOT NULL OR COALESCE(tr.status, 'open') <> 'open' OR tr.archived_at IS NOT NULL)`

// resolvedSQL: task t is completed or closed (ADR 0031).
const resolvedSQL = `(t.acceptance_id IS NOT NULL OR t.closed_at IS NOT NULL)`

var taskSelect = `
SELECT t.id, t.project_id, p.title, t.title, t.prompt,
  t.state, t.tree_id, tr.title, ` + runBySQL + `, t.review, ` + effectiveReviewSQL + `, ` + readinessSQL + `,
  COALESCE((SELECT jsonb_agg(n.need_id ORDER BY n.need_id) FROM task_needs n WHERE n.task_id = t.id), '[]'::jsonb),
  COALESCE((SELECT jsonb_agg(n.task_id ORDER BY n.task_id) FROM task_needs n WHERE n.need_id = t.id), '[]'::jsonb),
  t.ready_at, t.launch_attempt, t.last_error,
  t.launched_at, t.finished_at, (obs.observation->>'startedAt')::timestamptz, (obs.observation->>'endedAt')::timestamptz, substr(obs.observation #>> '{reply,text}',1,1000), (obs.observation #>> '{reply,updatedAt}')::timestamptz,
  t.created_at, t.updated_at,
  t.schedule_id, sc.title, (SELECT observation->>'title' FROM execution_observations WHERE session_id=t.origin_session_id),
  COALESCE((SELECT jsonb_agg(jsonb_build_object('id', a.id, 'name', a.name, 'mimeType', a.mime_type,
    'sizeBytes', a.size_bytes) ORDER BY a.id) FROM task_attachments a WHERE a.task_id = t.id), '[]'::jsonb),
  (SELECT max(e.at) FROM task_events e WHERE e.task_id = t.id AND e.to_state = t.state), (obs.observation->>'updatedAt')::timestamptz,
  t.archived_at, t.run_discarded_at, tr.status, tr.paused_at IS NOT NULL, ` + unstartedSQL + `,
  t.connection_id,t.session_id,t.origin_session_id,
 (SELECT jsonb_build_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=t.session_id),
 (SELECT jsonb_build_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=t.origin_session_id),t.acceptance_id,t.acceptance_revision,t.state_revision,t.answered_revision,(SELECT accepted_at FROM task_acceptances a WHERE a.id=t.acceptance_id),(SELECT provenance FROM task_acceptances a WHERE a.id=t.acceptance_id),(SELECT CASE WHEN a.attribution::jsonb->'actor'->>'kind'='agent' THEN 'agent' WHEN a.provenance<>'user' THEN 'system' ELSE 'user' END FROM task_acceptances a WHERE a.id=t.acceptance_id),
 t.closed_at,t.closed_by,t.close_reason,t.closed_with_tree,COALESCE((SELECT jsonb_agg(n.need_id ORDER BY n.need_id) FROM task_needs n JOIN tasks d ON d.id = n.need_id WHERE n.task_id = t.id AND d.closed_at IS NOT NULL), '[]'::jsonb),t.execution_config,
 t.auto_machine,hc.harness,COALESCE(hc.active,false),COALESCE(hc.label,''),t.created_by_user_id,t.source_machine_id,t.binding_id,t.workspace_pin,
 CASE WHEN d.task_id IS NOT NULL THEN jsonb_build_object('bindingId',COALESCE(d.binding_id,0),'path',d.workspace,'source','pinned','externalId',d.external_project_id)
      WHEN t.workspace_pin IS NOT NULL THEN jsonb_build_object('bindingId',COALESCE(b.id,0),'path',t.workspace_pin->>'root',
       'source',CASE WHEN t.binding_id IS NULL AND b.id IS NOT NULL THEN 'primary' ELSE 'chosen' END,'externalId',t.workspace_pin->>'externalId')
      WHEN t.launch_attempt>0 AND b.id IS NOT NULL THEN jsonb_build_object('bindingId',b.id,'path',b.workspace,'externalId',b.external_project_id,'source',CASE WHEN t.binding_id IS NULL THEN 'primary' ELSE 'chosen' END)
 END,
 ` + agentRunSQL + `,
 CASE WHEN lb.task_id IS NOT NULL THEN jsonb_build_object('code',lb.code,'reason',lb.reason,'since',lb.since,'retryAt',lb.retry_at) END,
 obs.observation->>'state',
 ` + pauseSQL + `,
 ` + scopeColumns("task_scopes", "task_id", "t.id") + `
FROM tasks t
JOIN projects p ON p.id = t.project_id
LEFT JOIN harness_connections hc ON hc.id = t.connection_id
LEFT JOIN task_trees tr ON tr.id = t.tree_id
LEFT JOIN task_launch_blocks lb ON lb.task_id = t.id AND ` + automaticSQL + `
LEFT JOIN execution_observations obs ON obs.session_id=t.session_id
LEFT JOIN schedules sc ON sc.id = t.schedule_id
LEFT JOIN task_launch_destinations d ON d.task_id=t.id AND d.attempt=t.launch_attempt
 AND NOT EXISTS (SELECT 1 FROM execution_attempts a WHERE t.state='backlog'
   AND a.task_id=t.id AND a.attempt=t.launch_attempt AND a.phase='rejected')
LEFT JOIN project_bindings b ON ` + projectedBindingSQL("t")

// projectedBindingSQL only associates a legacy binding with a pin when both
// still describe the same workspace.
func projectedBindingSQL(owner string) string {
	return effectiveBindingSQL(owner) + ` AND (` + owner + `.workspace_pin IS NULL OR (
b.external_project_id=` + owner + `.workspace_pin->>'externalId' AND b.workspace=` + owner + `.workspace_pin->>'root'))`
}

func scanTask(row rowScanner) (store.Task, error) {
	var t store.Task
	err := row.Scan(append([]any{&t.ID, &t.ProjectID, &t.ProjectTitle, &t.Title, &t.Prompt,
		&t.State, &t.TreeID, &t.TreeTitle,
		&t.RunBy, &t.Review, &t.EffectiveReview, &t.Readiness, &t.Needs, &t.Dependents, &t.ReadyAt,
		&t.LaunchAttempt, &t.LastError, &t.LaunchedAt, &t.FinishedAt, &t.RunStartedAt, &t.RunEndedAt,
		&t.LastWordPreview, &t.LastWordAt, &t.CreatedAt,
		&t.UpdatedAt, &t.ScheduleID, &t.ScheduleTitle,
		&t.OriginSessionTitle, &t.Attachments,
		&t.StateSince, &t.SessionUpdatedAt, &t.ArchivedAt, &t.RunDiscardedAt, &t.TreeStatus, &t.TreePaused, &t.Deletable,
		&t.ConnectionID, &t.SessionIdentityID, &t.OriginSessionIdentityID, &t.Session, &t.OriginSession, &t.AcceptanceID, &t.AcceptanceRevision, &t.StateRevision, &t.AnsweredRevision, &t.CompletedAt, &t.CompletionProvenance, &t.CompletedBy, &t.ClosedAt, &t.ClosedBy, &t.CloseReason, &t.ClosedWithTree, &t.ClosedNeeds, &t.ExecutionConfig, &t.AutoMachine, &t.Harness, &t.ConnectionActive, &t.ConnectionLabel, &t.CreatedBy, &t.SourceMachineID, &t.BindingID, &t.WorkspacePin, &t.Workspace, &t.AgentRun, &t.LaunchBlock, &t.SessionState, &t.Pause}, scanScope(&t.WorkScopeFields)...)...)
	if err != nil {
		return store.Task{}, notFound(err)
	}
	store.DeriveTask(&t)
	if t.Session != nil {
		t.ExternalSessionID = &t.Session.ExternalSessionID
	}
	t.LastWordPreview = store.Preview(t.LastWordPreview)
	store.FlattenLastNote(t.AgentRun)
	t.Needs = nonNilIDs(t.Needs)
	t.ClosedNeeds = nonNilIDs(t.ClosedNeeds)
	t.Dependents = nonNilIDs(t.Dependents)
	return t, nil
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func collectTasks(rows *rowSet, err error) ([]store.Task, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r tasks) Get(ctx context.Context, id int64) (store.Task, error) {
	return scanTask(r.QueryRow(ctx, taskSelect+` WHERE t.id = $1`, id))
}

// taskWhere is List's and Count's filter (without After and Limit).
func taskWhere(f store.TaskFilter) where {
	var w where
	if f.Viewer != nil {
		w.add(visibleSQL(&w, f.Viewer, "task_scopes", "task_id", "t.id"))
	}
	if f.OriginSession != nil {
		w.add("t.origin_session_id = (SELECT id FROM session_identities WHERE connection_id=" + w.arg(f.OriginSession.ConnectionID) + " AND external_id=" + w.arg(f.OriginSession.ExternalSessionID) + ")")
	}
	if f.ProjectID != nil {
		w.add("t.project_id = " + w.arg(*f.ProjectID))
	}
	if f.ScheduleID != nil {
		w.add("t.schedule_id = " + w.arg(*f.ScheduleID))
	}
	if len(f.States) > 0 {
		states := make([]string, len(f.States))
		for i, st := range f.States {
			states[i] = string(st)
		}
		w.add("t.state = ANY(" + w.arg(states) + "::text[])")
	}
	if f.Q != "" {
		w.add(searchTasks(&w, f.Q))
	}
	if f.From != nil {
		w.add("t.created_at >= " + w.arg(*f.From))
	}
	if f.To != nil {
		w.add("t.created_at < " + w.arg(*f.To))
	}
	if f.CompletedFrom != nil {
		w.add(completedAtSQL("t") + " >= " + w.arg(*f.CompletedFrom))
	}
	if f.Readiness != "" {
		w.add("(" + readinessSQL + ") = " + w.arg(string(f.Readiness)))
	}
	switch f.FinishedView() {
	case "all":
	case "true":
		w.add(resolvedSQL)
	default:
		w.add("NOT " + resolvedSQL)
		w.add("NOT " + shelvedSQL)
	}
	if f.Completed != nil {
		if *f.Completed {
			w.add(resolvedSQL)
		} else {
			w.add("NOT " + resolvedSQL)
		}
	}
	if f.CompletedBefore != nil {
		w.add(completedAtSQL("t") + " < " + w.arg(*f.CompletedBefore))
	}
	if f.NoTree {
		w.add("t.tree_id IS NULL")
	}
	return w
}

// completedAtSQL: task alias's completion time: its acceptance's, else when
// it was closed (NULL while neither).
func completedAtSQL(alias string) string {
	return "COALESCE((SELECT a.accepted_at FROM task_acceptances a WHERE a.id=" + alias + ".acceptance_id), " + alias + ".closed_at)"
}

// taskSortKey: the expression a task list sorts on (newest first, then id).
func taskSortKey(sort store.ListSort, alias string) string {
	if sort == store.SortCompleted {
		return completedAtSQL(alias)
	}
	return alias + ".created_at"
}

func (r tasks) List(ctx context.Context, f store.TaskFilter) ([]store.Task, error) {
	w := taskWhere(f)
	if f.After != nil {
		w.add("(" + taskSortKey(f.Sort, "t") + ", t.id) < (SELECT " + taskSortKey(f.Sort, "c") + ", c.id FROM tasks c WHERE c.id = " + w.arg(*f.After) + ")")
	}
	q := taskSelect + w.sql() + ` ORDER BY ` + taskSortKey(f.Sort, "t") + ` DESC, t.id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ` + w.arg(f.Limit)
	}
	rows, err := r.Query(ctx, q, w.args...)
	return collectTasks(rows, err)
}

func (r tasks) Count(ctx context.Context, f store.TaskFilter) (int, error) {
	w := taskWhere(f)
	var n int
	err := r.QueryRow(ctx, `SELECT count(*) FROM tasks t LEFT JOIN task_trees tr ON tr.id = t.tree_id`+w.sql(), w.args...).Scan(&n)
	return n, err
}

// readySinceSQL orders ready work: when its needs were completed, else
// when it entered backlog, else its creation.
const readySinceSQL = `COALESCE(t.ready_at, (SELECT max(e.at) FROM task_events e WHERE e.task_id = t.id AND e.to_state = t.state), t.created_at)`

func (r tasks) Ready(ctx context.Context, f store.ReadyFilter) ([]store.Task, error) {
	var w where
	w.add("t.state = 'backlog'")
	w.add("(" + readinessSQL + ") = 'ready'")
	w.add(runBySQL + " = 'agent'")
	w.add("NOT " + shelvedSQL)
	w.add("tr.paused_at IS NULL")
	w.add("NOT EXISTS (SELECT 1 FROM agent_claims c WHERE c.task_id = t.id AND c.ended_at IS NULL)")
	if f.Viewer != nil {
		w.add(visibleSQL(&w, f.Viewer, "task_scopes", "task_id", "t.id"))
	}
	if f.ProjectID != nil {
		w.add("t.project_id = " + w.arg(*f.ProjectID))
	}
	if f.TreeID != nil {
		w.add("t.tree_id = " + w.arg(*f.TreeID))
	}
	q := taskSelect + w.sql() + ` ORDER BY ` + readySinceSQL + `, t.id`
	if f.Limit > 0 {
		q += ` LIMIT ` + w.arg(f.Limit)
	}
	rows, err := r.Query(ctx, q, w.args...)
	return collectTasks(rows, err)
}

func (r tasks) Pollable(ctx context.Context, includeStale bool) ([]store.Task, error) {
	// failed|interrupted|cancelled sessions may receive follow-ups and
	// can run again. Poll them for 10 minutes after the last change, then
	// whenever the stored observation shows activity.
	rows, err := r.Query(ctx, taskSelect+`
WHERE (t.session_id IS NOT NULL OR t.state='launching') AND (
  t.state IN ('launching', 'running', 'needs_input')
  OR (t.state = 'done' AND ((t.acceptance_id IS NULL AND $1::boolean) OR t.updated_at > `+nowPlusSQL("-1 hour")+`))
  OR (t.state IN ('failed', 'interrupted', 'cancelled') AND (
    t.updated_at > `+nowPlusSQL("-10 minutes")+`
    OR COALESCE((SELECT observation->'active' IN ('true'::jsonb, '1'::jsonb) FROM execution_observations WHERE session_id=t.session_id), false)))
)
ORDER BY t.id`, includeStale)
	return collectTasks(rows, err)
}

func (r tasks) BySession(ctx context.Context, ref store.SessionRef) (store.Task, error) {
	return scanTask(r.QueryRow(ctx, taskSelect+` WHERE t.session_id=(SELECT id FROM session_identities WHERE connection_id=$1 AND external_id=$2)`, ref.ConnectionID, ref.ExternalSessionID))
}

func (r tasks) BySessionID(ctx context.Context, sessionID int64) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, "SELECT id FROM tasks WHERE session_id=$1", sessionID).Scan(&id)
	return id, notFound(err)
}

func (r tasks) SessionOccupied(ctx context.Context, sessionID, taskID int64) (bool, error) {
	var occupied bool
	err := r.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE session_id=$1 AND id<>$2)`, sessionID, taskID).Scan(&occupied)
	return occupied, err
}

func (r tasks) Events(ctx context.Context, taskID int64) ([]store.TaskEvent, error) {
	rows, err := r.Query(ctx,
		`SELECT id, task_id, from_state, to_state, detail, at, `+attributionColumns("task_events.attribution")+` FROM task_events WHERE task_id = $1 ORDER BY at, id`, taskID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(r rowScanner) (store.TaskEvent, error) {
		var e store.TaskEvent
		err := r.Scan(&e.ID, &e.TaskID, &e.FromState, &e.ToState, &e.Detail, &e.At, &e.Attribution, &e.Actor.DisplayName)
		return e, err
	})
}

func (r tasks) AddEvent(ctx context.Context, taskID int64, from *store.TaskState, to store.TaskState, detail string, observedAt *time.Time, attribution store.Attribution) (time.Time, error) {
	var f *string
	if from != nil {
		v := string(*from)
		f = &v
	}
	var at time.Time
	err := r.QueryRow(ctx, `INSERT INTO task_events (task_id, from_state, to_state, detail, at, attribution) VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz,`+nowSQL+`), $6) RETURNING at`, taskID, f, string(to), detail, observedAt, attribution).Scan(&at)
	return at, err
}

func (r tasks) JournalState(ctx context.Context, id int64) (store.TaskJournalState, error) {
	var s store.TaskJournalState
	err := r.QueryRow(ctx, `SELECT tree_id, session_id, title, launch_attempt, recorded_work FROM tasks WHERE id = $1`, id).
		Scan(&s.TreeID, &s.SessionID, &s.Title, &s.LaunchAttempt, &s.RecordedWork)
	return s, notFound(err)
}

func (r tasks) MarkRecordedWork(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET recorded_work = true WHERE id = $1`, id)
	return err
}

func (r tasks) ProjectBySession(ctx context.Context, sessionID int64) (*int64, error) {
	var p *int64
	err := r.QueryRow(ctx, `SELECT project_id FROM tasks WHERE session_id = $1`, sessionID).Scan(&p)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r tasks) Insert(ctx context.Context, in store.TaskInsert) (int64, error) {
	var id int64
	runBy := in.RunBy
	if runBy == "" {
		runBy = store.RunByStage
	}
	err := r.QueryRow(ctx, `
INSERT INTO tasks (project_id, title, prompt, schedule_id, run_by, review,
  connection_id, origin_session_id, execution_config, created_by_user_id, source_machine_id, binding_id, workspace_pin, auto_machine)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		in.ProjectID, in.Title, in.Prompt, in.ScheduleID, runBy, in.Review,
		in.ConnectionID, in.OriginSessionID, in.ExecutionConfig, in.CreatedBy, in.SourceMachineID, in.BindingID, in.WorkspacePin, in.AutoMachine,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, scopeNew(ctx, r.runner, id, scopeNewTaskSQL)
}

func (r tasks) EditState(ctx context.Context, id int64) (store.TaskEditState, error) {
	var e store.TaskEditState
	err := r.QueryRow(ctx, `SELECT state, execution_config, connection_id, project_id, binding_id, workspace_pin FROM tasks WHERE id = $1`, id).
		Scan(&e.State, &e.ExecutionConfig, &e.ConnectionID, &e.ProjectID, &e.BindingID, &e.WorkspacePin)
	return e, notFound(err)
}

func (r tasks) Update(ctx context.Context, id int64, u store.TaskUpdate) error {
	var w where
	w.arg(id)
	var sets []string
	if u.ClearLaunchError {
		sets = append(sets, "last_error = NULL")
	}
	set := func(col string, v any) { sets = append(sets, col+" = "+w.arg(v)) }
	if u.ConnectionID.Set {
		set("connection_id", u.ConnectionID.Ptr())
	}
	if u.ExecutionConfig.Set {
		set("execution_config", u.ExecutionConfig.Ptr())
	}
	if u.ProjectID.Set {
		set("project_id", u.ProjectID.V)
	}
	if u.BindingID.Set {
		set("binding_id", u.BindingID.Ptr())
	}
	if u.WorkspacePin.Set {
		set("workspace_pin", u.WorkspacePin.Ptr())
	}
	if u.AutoMachine.Set {
		set("auto_machine", u.AutoMachine.V)
	}
	if u.Title.Set {
		set("title", u.Title.V)
	}
	if u.Prompt.Set {
		set("prompt", u.Prompt.V)
	}
	if u.RunBy.Set {
		set("run_by", u.RunBy.V)
	}
	if u.Review.Set {
		set("review", u.Review.Ptr())
	}
	sets = append(sets, "updated_at = "+nowSQL)
	_, err := r.Exec(ctx, `UPDATE tasks SET `+strings.Join(sets, ", ")+` WHERE id = $1`, w.args...)
	return err
}

func (r tasks) Deletability(ctx context.Context, id int64) (store.TaskState, bool, error) {
	var state store.TaskState
	var unstarted bool
	err := r.QueryRow(ctx, `SELECT t.state, `+unstartedSQL+` FROM tasks t WHERE t.id = $1`, id).Scan(&state, &unstarted)
	return state, unstarted, notFound(err)
}

func (r tasks) Delete(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	return err
}

func (r tasks) TreeID(ctx context.Context, id int64) (*int64, error) {
	var tree *int64
	err := r.QueryRow(ctx, `SELECT tree_id FROM tasks WHERE id = $1`, id).Scan(&tree)
	return tree, notFound(err)
}

func (r tasks) SetArchived(ctx context.Context, id int64, archived bool) error {
	if !archived {
		_, err := r.Exec(ctx, `UPDATE tasks SET archived_at = NULL, updated_at = `+nowSQL+` WHERE id = $1 AND archived_at IS NOT NULL`, id)
		return err
	}
	_, err := r.Exec(ctx, `UPDATE tasks SET archived_at = `+nowSQL+`, updated_at = `+nowSQL+` WHERE id = $1 AND archived_at IS NULL`, id)
	return err
}

func (r tasks) Unarchive(ctx context.Context, id int64) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tasks SET archived_at = NULL WHERE id = $1 AND archived_at IS NOT NULL`, id)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r tasks) BumpStateRevision(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET state_revision = state_revision + 1 WHERE id = $1`, id)
	return err
}

func (r tasks) SetAnswered(ctx context.Context, id int64, revision int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET answered_revision = $2 WHERE id = $1`, id, revision)
	return err
}

func (r tasks) Touch(ctx context.Context, id int64) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tasks SET updated_at = `+nowSQL+` WHERE id = $1`, id)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r tasks) LaunchState(ctx context.Context, id int64) (store.TaskLaunchState, error) {
	var s store.TaskLaunchState
	err := r.QueryRow(ctx, `SELECT state, launch_attempt, COALESCE(launch_request_id, '') FROM tasks WHERE id = $1`, id).
		Scan(&s.State, &s.Attempt, &s.RequestID)
	return s, notFound(err)
}

func (r tasks) ApplyTransition(ctx context.Context, t store.Transition, sessionID *int64) (int, string, error) {
	var attempt int
	var requestID string
	err := r.QueryRow(ctx, `
UPDATE tasks SET
  state = $2::text,
  launch_attempt = launch_attempt + CASE WHEN $3::boolean THEN 1 ELSE 0 END,
  launch_request_id = CASE WHEN $3::boolean THEN 'task-' || id || '-' || $7::text ELSE launch_request_id END,
  session_id = CASE WHEN $3::boolean THEN NULL WHEN $4::bigint IS NOT NULL THEN $4::bigint ELSE session_id END,
  scheduled_hold = CASE WHEN $3::boolean THEN false ELSE scheduled_hold END,
  run_discarded_at = CASE WHEN $2::text <> 'backlog' THEN NULL ELSE run_discarded_at END,
  launched_at = CASE WHEN $4::bigint IS NOT NULL THEN `+nowSQL+` ELSE launched_at END,
  last_error = CASE WHEN $3::boolean THEN NULL WHEN $5::text IS NOT NULL THEN $5::text ELSE last_error END,
  finished_at = CASE WHEN $3::boolean THEN NULL
                     WHEN $6::boolean AND finished_at IS NULL THEN COALESCE($8::timestamptz,`+nowSQL+`) ELSE finished_at END,
  ready_at = CASE WHEN $3::boolean THEN NULL ELSE ready_at END,
  updated_at = `+nowSQL+`
WHERE id = $1 RETURNING launch_attempt, COALESCE(launch_request_id, '')`,
		t.TaskID, string(t.To), t.BeginAttempt, sessionID, t.LastError, t.To.Finished(), newUUID(), t.ObservedAt,
	).Scan(&attempt, &requestID)
	return attempt, requestID, err
}

func (r tasks) Confirm(ctx context.Context, a store.Attempt, state string, sessionID int64, endedAt *time.Time) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE tasks SET state=$3::text,session_id=$4,last_error=NULL,launched_at=COALESCE(launched_at,`+nowSQL+`),finished_at=CASE WHEN $3::text IN ('done','failed','interrupted','cancelled') THEN COALESCE($5::timestamptz,`+nowSQL+`) ELSE NULL END,updated_at=`+nowSQL+` WHERE id=$1 AND launch_attempt=$2 AND state='launching'`, a.TaskID, a.Number, state, sessionID, endedAt)
	return err == nil && res.RowsAffected() == 1, err
}

func (r tasks) Reject(ctx context.Context, a store.Attempt, reason string) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET state='backlog',last_error=$3,scheduled_hold=true,updated_at=`+nowSQL+` WHERE id=$1 AND launch_attempt=$2 AND state='launching'`, a.TaskID, a.Number, reason)
	return err
}

func (r tasks) SetLaunchError(ctx context.Context, a store.Attempt, msg string) error {
	_, err := r.Exec(ctx, "UPDATE tasks SET last_error=$3 WHERE id=$1 AND launch_attempt=$2 AND state='launching'", a.TaskID, a.Number, msg)
	return err
}

func (r tasks) NoteBlocked(ctx context.Context, id int64, reason string) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tasks SET last_error=$2,updated_at=`+nowSQL+` WHERE id=$1 AND state='backlog'`, id, reason)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r tasks) LaunchBlocks(ctx context.Context, ids []int64) ([]store.LaunchBlockState, error) {
	rows, err := r.Query(ctx, `SELECT b.task_id, COALESCE(t.connection_id, 0), b.code, b.reason, b.since, b.retry_at, b.failures
FROM task_launch_blocks b JOIN tasks t ON t.id = b.task_id WHERE b.task_id = ANY($1::bigint[]) ORDER BY b.task_id`, ids)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.LaunchBlockState, error) {
		var b store.LaunchBlockState
		err := row.Scan(&b.TaskID, &b.ConnectionID, &b.Code, &b.Reason, &b.Since, &b.RetryAt, &b.Failures)
		return b, err
	})
}

func (r tasks) CountLaunchBlocks(ctx context.Context, code string) (int, error) {
	var n int
	err := r.QueryRow(ctx, `SELECT count(*) FROM task_launch_blocks WHERE code = $1`, code).Scan(&n)
	return n, err
}

func (r tasks) SetLaunchBlock(ctx context.Context, b store.LaunchBlockState) error {
	_, err := r.Exec(ctx, `INSERT INTO task_launch_blocks (task_id, code, reason, since, retry_at, failures) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (task_id) DO UPDATE SET code = excluded.code, reason = excluded.reason, since = excluded.since, retry_at = excluded.retry_at, failures = excluded.failures`,
		b.TaskID, b.Code, b.Reason, b.Since, b.RetryAt, b.Failures)
	return err
}

func (r tasks) ClearLaunchBlock(ctx context.Context, id int64, held bool) error {
	_, err := r.Exec(ctx, `DELETE FROM task_launch_blocks WHERE task_id = $1 AND ($2::boolean OR retry_at IS NOT NULL)`, id, held)
	return err
}

func (r tasks) SweepLaunchBlocks(ctx context.Context) error {
	_, err := r.Exec(ctx, `DELETE FROM task_launch_blocks WHERE task_id NOT IN (SELECT t.id FROM task_launch_blocks b
JOIN tasks t ON t.id = b.task_id LEFT JOIN task_trees tr ON tr.id = t.tree_id WHERE t.state = 'launching' OR `+automaticSQL+`)`)
	return err
}

const pauseSQL = `CASE WHEN t.pause_when IS NOT NULL THEN jsonb_build_object('when',t.pause_when,'by',t.pause_by,'requestedAt',t.pause_requested_at,'pausedAt',t.paused_at,'withTree',t.pause_with_tree) END`

func (r tasks) Pause(ctx context.Context, id int64) (*store.TaskPause, error) {
	var p *store.TaskPause
	err := r.QueryRow(ctx, `SELECT `+pauseSQL+` FROM tasks t WHERE t.id=$1`, id).Scan(&p)
	return p, notFound(err)
}

func (r tasks) RequestPause(ctx context.Context, id int64, when store.PauseWhen, by store.By, withTree bool) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET pause_when=$2,pause_by=$3,pause_with_tree=$4,pause_requested_at=`+nowSQL+`,paused_at=NULL,updated_at=`+nowSQL+` WHERE id=$1`, id, when, by, withTree)
	return err
}

func (r tasks) SetPaused(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET paused_at=`+nowSQL+`,updated_at=`+nowSQL+` WHERE id=$1 AND pause_when IS NOT NULL AND paused_at IS NULL`, id)
	return err
}

func (r tasks) ClearPause(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET pause_when=NULL,pause_by=NULL,pause_requested_at=NULL,paused_at=NULL,pause_with_tree=false,updated_at=`+nowSQL+` WHERE id=$1 AND pause_when IS NOT NULL`, id)
	return err
}

func (r tasks) CloseState(ctx context.Context, id int64) (store.TaskClose, error) {
	var c store.TaskClose
	err := r.QueryRow(ctx, `SELECT closed_at, closed_by, close_reason, closed_with_tree FROM tasks WHERE id = $1`, id).Scan(&c.At, &c.By, &c.Reason, &c.WithTree)
	return c, notFound(err)
}

func (r tasks) Close(ctx context.Context, id int64, by store.By, reason *string) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET closed_at=`+nowSQL+`,closed_by=$2,close_reason=$3,closed_with_tree=false,ready_at=NULL,updated_at=`+nowSQL+` WHERE id=$1`, id, by, reason)
	return err
}

func (r tasks) Reopen(ctx context.Context, id int64) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tasks SET closed_at=NULL,closed_by=NULL,close_reason=NULL,closed_with_tree=false,updated_at=`+nowSQL+` WHERE id=$1 AND closed_at IS NOT NULL`, id)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r tasks) DiscardRun(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE tasks SET run_discarded_at=`+nowSQL+`,session_id=NULL,updated_at=`+nowSQL+` WHERE id=$1 AND state='backlog'`, id)
	return err
}

func (r tasks) HoldScheduled(ctx context.Context, id int64, reason string) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tasks SET scheduled_hold=true,last_error=$2,updated_at=`+nowSQL+` WHERE id=$1 AND state='backlog' AND launch_attempt=0 AND NOT scheduled_hold`, id, reason)
	return err == nil && tag.RowsAffected() > 0, err
}
