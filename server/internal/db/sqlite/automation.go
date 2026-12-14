package sqlite

import (
	"context"
	"fmt"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// automationTable is the scope table and key column holding kind's
// automation (#899).
func automationTable(kind store.WorkKind) (string, string, error) {
	switch kind {
	case store.WorkTask:
		return "task_scopes", "task_id", nil
	case store.WorkSchedule:
		return "schedule_scopes", "schedule_id", nil
	}
	return "", "", fmt.Errorf("automation: unknown kind %q", kind)
}

func (r teamScopes) Automations(ctx context.Context, kind store.WorkKind, ids []int64) (map[int64]store.Automation, error) {
	table, col, err := automationTable(kind)
	if err != nil {
		return nil, err
	}
	out := map[int64]store.Automation{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.Query(ctx, `SELECT `+col+`, authorizer_user_id, automation_state, instruction_revision, approved_revision
		FROM `+table+` WHERE `+col+` IN (SELECT value FROM json_each($1))`, jsonArray(ids))
	if err != nil {
		return nil, err
	}
	refs, err := collectRows(rows, func(row rowScanner) (store.AutomationRef, error) {
		ref := store.AutomationRef{Kind: kind}
		return ref, row.Scan(append([]any{&ref.ID}, scanAutomation(&ref.Automation)...)...)
	})
	for _, ref := range refs {
		out[ref.ID] = ref.Automation
	}
	return out, err
}

func (r teamScopes) SetAutomation(ctx context.Context, kind store.WorkKind, id int64, a store.Automation) error {
	table, col, err := automationTable(kind)
	if err != nil {
		return err
	}
	res, err := r.Exec(ctx, `UPDATE `+table+` SET authorizer_user_id = $2, automation_state = $3, instruction_revision = $4, approved_revision = $5
		WHERE `+col+` = $1`, id, a.AuthorizerUserID, a.State, a.InstructionRevision, a.ApprovedRevision)
	if err != nil {
		return err
	}
	if res.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return nil
}

func (r teamScopes) AuthorizedAutomation(ctx context.Context, teamID int64) ([]store.AutomationRef, error) {
	rows, err := r.Query(ctx, `
SELECT 'schedule', schedule_id, authorizer_user_id, automation_state, instruction_revision, approved_revision
  FROM schedule_scopes WHERE team_id = $1 AND automation_state = 'authorized'
UNION ALL
SELECT 'task', s.task_id, s.authorizer_user_id, s.automation_state, s.instruction_revision, s.approved_revision
  FROM task_scopes s JOIN tasks t ON t.id = s.task_id
  WHERE s.team_id = $1 AND s.automation_state = 'authorized'
    AND t.state = 'backlog' AND t.acceptance_id IS NULL AND t.closed_at IS NULL AND t.archived_at IS NULL
ORDER BY 1, 2`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.AutomationRef, error) {
		var ref store.AutomationRef
		return ref, row.Scan(append([]any{&ref.Kind, &ref.ID}, scanAutomation(&ref.Automation)...)...)
	})
}
