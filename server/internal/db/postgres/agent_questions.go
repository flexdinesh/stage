//go:build postgres

package postgres

import (
	"context"
	"encoding/json"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type agentQuestions struct{ *runner }

func (t *tx) AgentQuestions() store.AgentQuestions { return agentQuestions{t.r} }

const agentQuestionColumns = `id,task_id,claim_id,request_id,digest,question,options,asked_by,asked_at,note_id,answer,answered_by,answered_at,answer_note_id,closed_at,close_reason`

func scanAgentQuestion(row rowScanner) (store.AgentQuestion, error) {
	var q store.AgentQuestion
	var options string
	err := row.Scan(&q.ID, &q.TaskID, &q.ClaimID, &q.RequestID, &q.Digest, &q.Question, &options, &q.AskedBy, &q.AskedAt, &q.NoteID,
		&q.Answer, &q.AnsweredBy, &q.AnsweredAt, &q.AnswerNoteID, &q.ClosedAt, &q.CloseReason)
	if err != nil {
		return q, notFound(err)
	}
	q.Options = []string{}
	if err := json.Unmarshal([]byte(options), &q.Options); err != nil {
		return q, err
	}
	return q, nil
}

func (r agentQuestions) Pending(ctx context.Context, taskID int64) (store.AgentQuestion, error) {
	return scanAgentQuestion(r.QueryRow(ctx, `SELECT `+agentQuestionColumns+` FROM agent_questions WHERE task_id=$1 AND answered_at IS NULL AND closed_at IS NULL`, taskID))
}

func (r agentQuestions) ByRequest(ctx context.Context, taskID int64, requestID string) (store.AgentQuestion, error) {
	return scanAgentQuestion(r.QueryRow(ctx, `SELECT `+agentQuestionColumns+` FROM agent_questions WHERE task_id=$1 AND request_id=$2`, taskID, requestID))
}

func (r agentQuestions) Get(ctx context.Context, taskID, id int64) (store.AgentQuestion, error) {
	return scanAgentQuestion(r.QueryRow(ctx, `SELECT `+agentQuestionColumns+` FROM agent_questions WHERE task_id=$1 AND id=$2`, taskID, id))
}

func (r agentQuestions) Insert(ctx context.Context, q store.NewAgentQuestion) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO agent_questions(task_id,claim_id,request_id,digest,question,options,asked_by,note_id,asked_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,`+nowSQL+`) RETURNING id`, q.TaskID, q.ClaimID, q.RequestID, q.Digest, q.Question, jsonArray(q.Options), q.AskedBy, q.NoteID).Scan(&id)
	return id, err
}

func (r agentQuestions) Answer(ctx context.Context, id int64, answer, actor string, noteID int64) (bool, error) {
	tag, err := r.Exec(ctx, `UPDATE agent_questions SET answer=$2,answered_by=$3,answer_note_id=$4,answered_at=`+nowSQL+`
WHERE id=$1 AND answered_at IS NULL AND closed_at IS NULL`, id, answer, actor, noteID)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r agentQuestions) Close(ctx context.Context, taskID int64, reason string) error {
	_, err := r.Exec(ctx, `UPDATE agent_questions SET closed_at=`+nowSQL+`,close_reason=$2 WHERE task_id=$1 AND answered_at IS NULL AND closed_at IS NULL`, taskID, reason)
	return err
}

func (r agentQuestions) ForClaim(ctx context.Context, claimID int64) ([]store.AgentQuestion, error) {
	rows, err := r.Query(ctx, `SELECT `+agentQuestionColumns+` FROM agent_questions WHERE claim_id=$1 ORDER BY id`, claimID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanAgentQuestion)
}
