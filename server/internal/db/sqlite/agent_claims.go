package sqlite

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// agentRunSQL is Task JSON's agentRun (taskSelect alias t): the latest claim
// for the task's current attempt when it is open or closed by a report
// (a released latest claim reads as none).
const agentRunSQL = `(SELECT json_object('active',json(CASE WHEN c.ended_at IS NULL THEN 'true' ELSE 'false' END),'actor',c.actor,
 'claimedAt',c.claimed_at,'reportedAt',c.reported_at,'endedAt',c.ended_at,'endReason',c.end_reason,
 'session',json((SELECT json_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=c.session_id)),
 'sessionTitle',(SELECT json_extract(observation,'$.title') FROM execution_observations WHERE session_id=c.session_id),
 'viaTree',json(CASE WHEN c.via_tree THEN 'true' ELSE 'false' END),'tookOver',json(CASE WHEN c.took_over THEN 'true' ELSE 'false' END))
 FROM (SELECT * FROM agent_claims l WHERE l.task_id=t.id AND l.launch_attempt=t.launch_attempt ORDER BY l.id DESC LIMIT 1) c WHERE c.ended_at IS NULL OR c.end_reason='reported')`

// treeClaimedSQL: task t's tree has an open agent claim (Stage launches no
// member on its own; released members read ready).
const treeClaimedSQL = `EXISTS (SELECT 1 FROM tree_agent_claims tc WHERE tc.tree_id = t.tree_id AND tc.ended_at IS NULL)`

type agentClaims struct{ *runner }

func (t *tx) AgentClaims() store.AgentClaims { return agentClaims{t.r} }

const agentClaimColumns = `id,task_id,launch_attempt,session_id,actor,via_tree,took_over,ended_at IS NOT NULL,end_reason,report_request_id,report_digest`

func scanAgentClaim(row rowScanner) (store.AgentClaim, error) {
	var c store.AgentClaim
	err := row.Scan(&c.ID, &c.TaskID, &c.LaunchAttempt, &c.SessionID, &c.Actor, &c.ViaTree, &c.TookOver, &c.Ended, &c.EndReason, &c.ReportRequestID, &c.ReportDigest)
	return c, notFound(err)
}

func (r agentClaims) Open(ctx context.Context, taskID int64) (store.AgentClaim, error) {
	return scanAgentClaim(r.QueryRow(ctx, `SELECT `+agentClaimColumns+` FROM agent_claims WHERE task_id=$1 AND ended_at IS NULL`, taskID))
}

func (r agentClaims) OpenBySession(ctx context.Context, ref store.SessionRef) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `SELECT c.task_id FROM agent_claims c JOIN session_identities s ON s.id=c.session_id
WHERE s.connection_id=$1 AND s.external_id=$2 AND c.ended_at IS NULL ORDER BY c.id DESC LIMIT 1`, ref.ConnectionID, ref.ExternalSessionID).Scan(&id)
	return id, notFound(err)
}

func (r agentClaims) ForAttempt(ctx context.Context, taskID int64, attempt int) (store.AgentClaim, error) {
	return scanAgentClaim(r.QueryRow(ctx, `SELECT `+agentClaimColumns+` FROM agent_claims WHERE task_id=$1 AND launch_attempt=$2 ORDER BY id DESC LIMIT 1`, taskID, attempt))
}

func (r agentClaims) ByReport(ctx context.Context, taskID int64, requestID string) (store.AgentClaim, error) {
	return scanAgentClaim(r.QueryRow(ctx, `SELECT `+agentClaimColumns+` FROM agent_claims WHERE task_id=$1 AND report_request_id=$2 ORDER BY id DESC LIMIT 1`, taskID, requestID))
}

func (r agentClaims) Insert(ctx context.Context, c store.NewAgentClaim) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO agent_claims(task_id,launch_attempt,session_id,actor,via_tree,took_over,claimed_at,reported_at)
VALUES($1,$2,$3,$4,$5,$6,`+nowSQL+`,`+nowSQL+`) RETURNING id`, c.TaskID, c.LaunchAttempt, c.SessionID, c.Actor, c.ViaTree, c.TookOver).Scan(&id)
	return id, err
}

func (r agentClaims) Touch(ctx context.Context, taskID int64) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET reported_at=`+nowSQL+` WHERE task_id=$1 AND ended_at IS NULL`, taskID)
	return err
}

func (r agentClaims) End(ctx context.Context, id int64, reason string, requestID, digest *string) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET ended_at=`+nowSQL+`,reported_at=`+nowSQL+`,end_reason=$2,report_request_id=$3,report_digest=$4 WHERE id=$1 AND ended_at IS NULL`, id, reason, requestID, digest)
	return err
}

func (r agentClaims) TreeOpen(ctx context.Context, treeID int64) (bool, error) {
	var open bool
	err := r.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tree_agent_claims WHERE tree_id=$1 AND ended_at IS NULL)`, treeID).Scan(&open)
	return open, err
}

func (r agentClaims) InsertTree(ctx context.Context, treeID int64, sessionID *int64, actor string) error {
	_, err := r.Exec(ctx, `INSERT INTO tree_agent_claims(tree_id,session_id,actor,claimed_at) VALUES($1,$2,$3,`+nowSQL+`)`, treeID, sessionID, actor)
	return err
}

func (r agentClaims) EndTree(ctx context.Context, treeID int64) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE tree_agent_claims SET ended_at=`+nowSQL+`,end_reason='released' WHERE tree_id=$1 AND ended_at IS NULL`, treeID)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r agentClaims) ForTrees(ctx context.Context, treeIDs []int64) (map[int64]store.TreeAgentRun, error) {
	out := map[int64]store.TreeAgentRun{}
	if len(treeIDs) == 0 {
		return out, nil
	}
	rows, err := r.Query(ctx, `SELECT c.tree_id,c.actor,c.claimed_at,
 (SELECT json_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=c.session_id),
 (SELECT json_extract(observation,'$.title') FROM execution_observations WHERE session_id=c.session_id)
FROM tree_agent_claims c WHERE c.ended_at IS NULL AND c.tree_id IN (SELECT value FROM json_each($1))`, jsonArray(treeIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tree int64
		var run store.TreeAgentRun
		if err := rows.Scan(&tree, &run.Actor, &run.ClaimedAt, &run.Session, &run.SessionTitle); err != nil {
			return nil, err
		}
		out[tree] = run
	}
	return out, rows.Err()
}
