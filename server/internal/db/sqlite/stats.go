package sqlite

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Stats (docs/storage.md "Stats"): reads only, over records other
// repositories write.
type stats struct{ *runner }

func (t *tx) Stats() store.StatsReads { return stats{t.r} }

// statsRunSQL: what a run used, as the columns of store.StatsRun, from task
// t and its session si (joined by statsSessionSQL). Work without a session
// used nothing: what its task asked for never ran.
func statsRunSQL(f store.StatsFilter) string {
	requested := `NULLIF(json_extract(t.execution_config,'$.model'),'')`
	model := `NULLIF(json_extract(o.observation,'$.config.model'),''),` + requested
	if f.Requested {
		model = requested
	}
	return `t.project_id,CASE WHEN si.id IS NULL THEN '' ELSE COALESCE(` + model + `,'') END,hc.machine_id,hc.harness`
}

// statsSessionSQL joins the session ref names and what ran it.
func statsSessionSQL(ref string) string {
	return `
LEFT JOIN session_identities si ON si.id=` + ref + `
LEFT JOIN harness_connections hc ON hc.id=si.connection_id
LEFT JOIN execution_observations o ON o.session_id=si.id`
}

// statsWhere starts a filter on task t: the viewer's work, one project.
func statsWhere(f store.StatsFilter) where {
	var w where
	if f.Viewer != nil {
		w.add(visibleSQL(&w, f.Viewer, "task_scopes", "task_id", "t.id"))
	}
	if f.ProjectID != nil {
		w.add("t.project_id = " + w.arg(*f.ProjectID))
	}
	return w
}

func within(w *where, col string, f store.StatsFilter) {
	w.add(col + " >= " + w.arg(f.From) + " AND " + col + " < " + w.arg(f.To))
}

func statsRunDests(r *store.StatsRun) []any {
	return []any{&r.ProjectID, &r.Model, &r.MachineID, &r.Harness}
}

func (r stats) Since(ctx context.Context, f store.StatsFilter) (*time.Time, error) {
	w := statsWhere(f)
	return rowTo[*time.Time](r.QueryRow(ctx, `SELECT min(at) FROM (
SELECT ts.recorded_at AS at FROM task_sessions ts JOIN tasks t ON t.id=ts.task_id`+w.sql()+`
UNION ALL SELECT a.accepted_at FROM tasks t JOIN task_acceptances a ON a.id=t.acceptance_id`+w.sql()+`) first`, w.args...))
}

func (r stats) counts(ctx context.Context, q string, w where) ([]store.StatsCount, error) {
	rows, err := r.Query(ctx, q+w.sql()+` GROUP BY 1,2,3,4`, w.args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.StatsCount, error) {
		var c store.StatsCount
		return c, row.Scan(append(statsRunDests(&c.Run), &c.Count)...)
	})
}

func (r stats) Completed(ctx context.Context, f store.StatsFilter) ([]store.StatsCount, error) {
	w := statsWhere(f)
	within(&w, "a.accepted_at", f)
	return r.counts(ctx, `SELECT `+statsRunSQL(f)+`,count(*) FROM tasks t
JOIN task_acceptances a ON a.id=t.acceptance_id`+statsSessionSQL("t.session_id"), w)
}

func (r stats) Sessions(ctx context.Context, f store.StatsFilter) ([]store.StatsCount, error) {
	w := statsWhere(f)
	within(&w, "ts.recorded_at", f)
	return r.counts(ctx, `SELECT `+statsRunSQL(f)+`,count(*) FROM task_sessions ts
JOIN tasks t ON t.id=ts.task_id`+statsSessionSQL("ts.session_id"), w)
}

// Spans pairs each move to running with the task's next event. Migration
// 0074 closed runs left open long after they ended; when they did is
// unknown, so they do not count.
func (r stats) Spans(ctx context.Context, f store.StatsFilter) ([]store.StatsSpan, error) {
	w := statsWhere(f)
	w.add("e.to_state = 'running' AND (e.ended IS NOT NULL OR t.state = 'running')")
	w.add("COALESCE(e.why,'') <> 'completed; follow-up execution no longer moves state'")
	w.add("e.at < " + w.arg(f.To) + " AND (e.ended IS NULL OR e.ended > " + w.arg(f.From) + ")")
	rows, err := r.Query(ctx, `SELECT `+statsRunSQL(f)+`,e.at,e.ended FROM (
 SELECT task_id,to_state,at,LEAD(at) OVER next AS ended,LEAD(detail) OVER next AS why
 FROM task_events WINDOW next AS (PARTITION BY task_id ORDER BY at,id)) e
JOIN tasks t ON t.id=e.task_id`+statsSessionSQL("t.session_id")+w.sql()+` ORDER BY e.at`, w.args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.StatsSpan, error) {
		var s store.StatsSpan
		return s, row.Scan(append(statsRunDests(&s.Run), &s.Start, &s.End)...)
	})
}

func (r stats) TreeMembers(ctx context.Context, f store.StatsFilter) ([]store.StatsMember, error) {
	w := statsWhere(f)
	w.add("(t.acceptance_id IS NOT NULL OR t.session_id IS NOT NULL)")
	from, to := w.arg(f.From), w.arg(f.To)
	w.add(`t.tree_id IN (SELECT m.tree_id FROM tasks m LEFT JOIN task_acceptances a ON a.id=m.acceptance_id
 WHERE m.tree_id IS NOT NULL GROUP BY m.tree_id
 HAVING count(*)=count(COALESCE(a.accepted_at,m.closed_at)) AND count(a.id)>0
 AND max(COALESCE(a.accepted_at,m.closed_at)) >= ` + from + ` AND max(COALESCE(a.accepted_at,m.closed_at)) < ` + to + `)`)
	rows, err := r.Query(ctx, `SELECT DISTINCT t.tree_id,`+statsRunSQL(f)+` FROM tasks t`+statsSessionSQL("t.session_id")+w.sql()+` ORDER BY t.tree_id`, w.args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.StatsMember, error) {
		var m store.StatsMember
		return m, row.Scan(append([]any{&m.TreeID}, statsRunDests(&m.Run)...)...)
	})
}

func (r stats) PullRequests(ctx context.Context, f store.StatsFilter) ([]store.StatsPullRequestRow, error) {
	w := statsWhere(f)
	w.add(`(d.pull_requests <> '[]' OR d.task_id IS NULL AND (p.pr_url IS NOT NULL OR p.id IS NULL AND json_extract(a.evidence,'$.prUrl') IS NOT NULL))`)
	rows, err := r.Query(ctx, `SELECT t.id,t.title,COALESCE(a.accepted_at,t.closed_at,d.updated_at,p.created_at),d.branch,d.pull_requests,
 CASE WHEN d.task_id IS NULL THEN p.pr_url END,CASE WHEN d.task_id IS NULL AND p.id IS NULL THEN a.evidence END
FROM tasks t LEFT JOIN task_work_details d ON d.task_id=t.id
LEFT JOIN task_acceptances a ON a.id=t.acceptance_id
LEFT JOIN task_publications p ON p.task_id=t.id AND p.revision=(SELECT max(l.revision) FROM task_publications l WHERE l.task_id=t.id)`+w.sql()+` ORDER BY t.id`, w.args...)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.StatsPullRequestRow, error) {
		var p store.StatsPullRequestRow
		return p, row.Scan(&p.TaskID, &p.TaskTitle, &p.At, &p.Branch, &p.PullRequests, &p.Published, &p.Evidence)
	})
}
