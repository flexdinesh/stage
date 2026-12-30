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
 'lastNote',json((SELECT json_object('preview',substr(j.text,1,2000),'at',j.created_at) FROM journal_entries j WHERE j.task_id=t.id AND j.kind='note' AND j.created_at>=c.claimed_at ORDER BY j.id DESC LIMIT 1)),
 'reporter',json(CASE WHEN c.reporter_label='' AND c.reporter_harness='' AND c.reporter_url='' THEN NULL ELSE json_object('label',c.reporter_label,'harness',c.reporter_harness,'url',c.reporter_url) END),
 'sessions',json((SELECT json_group_array(json(x)) FROM (SELECT json_object(
  'session',json((SELECT json_object('connectionId',connection_id,'externalSessionId',external_id) FROM session_identities WHERE id=a.session_id)),
  'sessionTitle',(SELECT json_extract(observation,'$.title') FROM execution_observations WHERE session_id=a.session_id),
  'reporter',json(CASE WHEN a.label='' AND a.harness='' AND a.url='' THEN NULL ELSE json_object('label',a.label,'harness',a.harness,'url',a.url) END),
  'actor',a.actor,'attachedAt',a.attached_at) x FROM agent_claim_sessions a WHERE a.claim_id=c.id ORDER BY a.id))))
 FROM (SELECT * FROM agent_claims l WHERE l.task_id=t.id AND l.launch_attempt=t.launch_attempt AND l.self_report=0 ORDER BY l.id DESC LIMIT 1) c WHERE c.ended_at IS NULL OR c.end_reason='reported')`

type agentClaims struct{ *runner }

func (t *tx) AgentClaims() store.AgentClaims { return agentClaims{t.r} }

const agentClaimColumns = `id,task_id,launch_attempt,session_id,actor,via_tree,took_over,exclusive,reporter_label,reporter_harness,reporter_url,ended_at IS NOT NULL,end_reason,report_request_id,report_digest,claimed_at,account_user_id,team_id`

func scanAgentClaim(row rowScanner) (store.AgentClaim, error) {
	var c store.AgentClaim
	err := row.Scan(&c.ID, &c.TaskID, &c.LaunchAttempt, &c.SessionID, &c.Actor, &c.ViaTree, &c.TookOver, &c.Exclusive, &c.Reporter.Label, &c.Reporter.Harness, &c.Reporter.URL, &c.Ended, &c.EndReason, &c.ReportRequestID, &c.ReportDigest, &c.ClaimedAt, &c.AccountUserID, &c.TeamID)
	return c, notFound(err)
}

func (r agentClaims) Open(ctx context.Context, taskID int64) (store.AgentClaim, error) {
	return scanAgentClaim(r.QueryRow(ctx, `SELECT `+agentClaimColumns+` FROM agent_claims WHERE task_id=$1 AND ended_at IS NULL`, taskID))
}

func (r agentClaims) OpenBySession(ctx context.Context, ref store.SessionRef) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `SELECT c.task_id FROM agent_claims c, session_identities s
WHERE s.connection_id=$1 AND s.external_id=$2 AND c.ended_at IS NULL
 AND (c.session_id=s.id OR EXISTS (SELECT 1 FROM agent_claim_sessions a WHERE a.claim_id=c.id AND a.session_id=s.id))
ORDER BY c.id DESC LIMIT 1`, ref.ConnectionID, ref.ExternalSessionID).Scan(&id)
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
	err := r.QueryRow(ctx, `INSERT INTO agent_claims(task_id,launch_attempt,session_id,actor,via_tree,took_over,self_report,execution_id,exclusive,reporter_label,reporter_harness,reporter_url,account_user_id,team_id,claimed_at,reported_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,`+nowSQL+`,`+nowSQL+`) RETURNING id`, c.TaskID, c.LaunchAttempt, c.SessionID, c.Actor, c.ViaTree, c.TookOver, c.SelfReport, c.ExecutionID, c.Exclusive,
		c.Reporter.Label, c.Reporter.Harness, c.Reporter.URL, c.AccountUserID, c.TeamID).Scan(&id)
	return id, err
}

func (r agentClaims) SetReporter(ctx context.Context, id int64, rep store.Reporter) error {
	_, err := r.Exec(ctx, `UPDATE agent_claims SET reporter_label=$2,reporter_harness=$3,reporter_url=$4 WHERE id=$1`, id, rep.Label, rep.Harness, rep.URL)
	return err
}

func (r agentClaims) AttachSession(ctx context.Context, a store.NewClaimSession) error {
	if a.SessionID == nil {
		_, err := r.Exec(ctx, `INSERT INTO agent_claim_sessions(claim_id,label,harness,url,actor,attached_at)
SELECT $1,$2,$3,$4,$5,`+nowSQL+` WHERE NOT EXISTS (SELECT 1 FROM agent_claim_sessions WHERE claim_id=$1 AND session_id IS NULL AND label=$2 AND harness=$3 AND url=$4)`,
			a.ClaimID, a.Reporter.Label, a.Reporter.Harness, a.Reporter.URL, a.Actor)
		return err
	}
	_, err := r.Exec(ctx, `INSERT INTO agent_claim_sessions(claim_id,session_id,label,harness,url,actor,attached_at) VALUES($1,$2,$3,$4,$5,$6,`+nowSQL+`)
ON CONFLICT(claim_id,session_id) WHERE session_id IS NOT NULL DO UPDATE SET label=excluded.label,harness=excluded.harness,url=excluded.url
 WHERE excluded.label<>'' OR excluded.harness<>'' OR excluded.url<>''`, a.ClaimID, *a.SessionID, a.Reporter.Label, a.Reporter.Harness, a.Reporter.URL, a.Actor)
	return err
}

func (r agentClaims) SessionReporter(ctx context.Context, claimID, sessionID int64) (store.Reporter, error) {
	var rep store.Reporter
	err := r.QueryRow(ctx, `SELECT label,harness,url FROM agent_claim_sessions WHERE claim_id=$1 AND session_id=$2`, claimID, sessionID).Scan(&rep.Label, &rep.Harness, &rep.URL)
	return rep, notFound(err)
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
