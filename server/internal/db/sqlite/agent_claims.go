package sqlite

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// agentRunSQL is Task JSON's agentRun (taskSelect alias t): the latest claim
// for the task's current attempt when it is open or closed by a report
// (a released latest claim reads as none). Self-reports are not claims on
// the work: they never read as agentRun. lastNote is the newest task note
// since the claim opened (raw text; scanTask flattens it to a preview).
const agentRunSQL = `(SELECT json_object('active',json(CASE WHEN c.ended_at IS NULL THEN 'true' ELSE 'false' END),'actor',c.actor,
 'claimedAt',c.claimed_at,'reportedAt',c.reported_at,'endedAt',c.ended_at,'endReason',c.end_reason,
 'session',json((SELECT json_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=c.session_id)),
 'sessionTitle',(SELECT json_extract(observation,'$.title') FROM execution_observations WHERE session_id=c.session_id),
 'viaTree',json(CASE WHEN c.via_tree THEN 'true' ELSE 'false' END),'tookOver',json(CASE WHEN c.took_over THEN 'true' ELSE 'false' END),'exclusive',json(CASE WHEN c.exclusive THEN 'true' ELSE 'false' END),
 'lastNote',json((SELECT json_object('preview',substr(j.text,1,2000),'at',j.created_at) FROM journal_entries j WHERE j.task_id=t.id AND j.kind='note' AND j.created_at>=c.claimed_at ORDER BY j.id DESC LIMIT 1)))
 FROM (SELECT * FROM agent_claims l WHERE l.task_id=t.id AND l.launch_attempt=t.launch_attempt AND l.self_report=0 ORDER BY l.id DESC LIMIT 1) c WHERE c.ended_at IS NULL OR c.end_reason='reported')`

type agentClaims struct{ *runner }

func (t *tx) AgentClaims() store.AgentClaims { return agentClaims{t.r} }

const agentClaimColumns = `id,task_id,launch_attempt,session_id,actor,via_tree,took_over,exclusive,ended_at IS NOT NULL,end_reason,report_request_id,report_digest,claimed_at`

func scanAgentClaim(row rowScanner) (store.AgentClaim, error) {
	var c store.AgentClaim
	err := row.Scan(&c.ID, &c.TaskID, &c.LaunchAttempt, &c.SessionID, &c.Actor, &c.ViaTree, &c.TookOver, &c.Exclusive, &c.Ended, &c.EndReason, &c.ReportRequestID, &c.ReportDigest, &c.ClaimedAt)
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

func (r agentClaims) SelfReportExecution(ctx context.Context, taskID int64, attempt int) (*string, error) {
	var execution *string
	err := r.QueryRow(ctx, `SELECT execution_id FROM agent_claims WHERE task_id=$1 AND launch_attempt=$2 AND self_report ORDER BY id DESC LIMIT 1`, taskID, attempt).Scan(&execution)
	if err = notFound(err); errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return execution, err
}

func (r agentClaims) ByReport(ctx context.Context, taskID int64, requestID string) (store.AgentClaim, error) {
	return scanAgentClaim(r.QueryRow(ctx, `SELECT `+agentClaimColumns+` FROM agent_claims WHERE task_id=$1 AND report_request_id=$2 ORDER BY id DESC LIMIT 1`, taskID, requestID))
}

func (r agentClaims) Insert(ctx context.Context, c store.NewAgentClaim) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO agent_claims(task_id,launch_attempt,session_id,actor,via_tree,took_over,self_report,execution_id,exclusive,claimed_at,reported_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,`+nowSQL+`,`+nowSQL+`) RETURNING id`, c.TaskID, c.LaunchAttempt, c.SessionID, c.Actor, c.ViaTree, c.TookOver, c.SelfReport, c.ExecutionID, c.Exclusive).Scan(&id)
	return id, err
}

func (r agentClaims) SetExclusive(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET exclusive=$2 WHERE id=$1 AND ended_at IS NULL`, id, true)
	return err
}

func (r agentClaims) Touch(ctx context.Context, taskID int64) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET reported_at=`+nowSQL+` WHERE task_id=$1 AND ended_at IS NULL`, taskID)
	return err
}

func (r agentClaims) End(ctx context.Context, id int64, reason string, requestID, digest *string) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET ended_at=`+nowSQL+`,reported_at=`+nowSQL+`,end_reason=$2,report_request_id=$3,report_digest=$4 WHERE id=$1 AND ended_at IS NULL`, id, reason, requestID, digest)
	return err
}
