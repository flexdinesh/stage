//go:build postgres

package postgres

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type instructions struct{ *runner }

func (t *tx) Instructions() store.InstructionsRows { return instructions{t.r} }

func (r instructions) Get(ctx context.Context, user int64) (store.Instructions, error) {
	var in store.Instructions
	err := notFound(r.QueryRow(ctx, `SELECT text, revision, updated_at FROM instructions WHERE user_id = $1`, user).Scan(&in.Text, &in.Revision, &in.UpdatedAt))
	if errors.Is(err, store.ErrNotFound) {
		return store.Instructions{}, nil
	}
	return in, err
}

func (r instructions) Save(ctx context.Context, user int64, text string, revision int64) (bool, error) {
	q, args := `UPDATE instructions SET text = $2, revision = revision + 1, updated_at = `+nowSQL+` WHERE user_id = $1 AND revision = $3`, []any{user, text, revision}
	if revision == 0 {
		q, args = `INSERT INTO instructions(user_id, text, updated_at) VALUES($1, $2, `+nowSQL+`) ON CONFLICT(user_id) DO NOTHING`, args[:2]
	}
	res, err := r.Exec(ctx, q, args...)
	return err == nil && res.RowsAffected() == 1, err
}

func (r instructions) Machines(ctx context.Context, machine int64) ([]store.MachineInstructions, error) {
	rows, err := r.Query(ctx, `SELECT m.id, m.label, COALESCE(r.owner_user_id, 1), COALESCE(i.enabled, FALSE), COALESCE(i.extra, ''), COALESCE(t.text, '')
FROM machines m LEFT JOIN machine_registrations r ON r.machine_id = m.id
LEFT JOIN machine_instructions i ON i.machine_id = m.id
LEFT JOIN instructions t ON t.user_id = COALESCE(r.owner_user_id, 1)
WHERE m.removed_at IS NULL AND ($1 = 0 OR m.id = $1) ORDER BY m.id`, machine)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.MachineInstructions, error) {
		var m store.MachineInstructions
		return m, row.Scan(&m.MachineID, &m.Label, &m.OwnerUserID, &m.On, &m.Extra, &m.Text)
	})
}

func (r instructions) SetMachine(ctx context.Context, machine int64, on bool, extra string) error {
	_, err := r.Exec(ctx, `INSERT INTO machine_instructions(machine_id, enabled, extra) VALUES($1, $2, $3)
ON CONFLICT(machine_id) DO UPDATE SET enabled = excluded.enabled, extra = excluded.extra`, machine, on, extra)
	return err
}

func (r instructions) ForgetMachine(ctx context.Context, machine int64) error {
	_, err := r.Exec(ctx, `DELETE FROM machine_instructions WHERE machine_id = $1`, machine)
	return err
}
