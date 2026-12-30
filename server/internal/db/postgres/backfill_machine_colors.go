//go:build postgres

package postgres

import (
	"context"
	"database/sql"

	"github.com/flexdinesh/stage/server/internal/db/backfill"
)

func runMachineColors(ctx context.Context, tx *sql.Tx) error {
	return backfill.AssignMachineColors(ctx, machineColorPort{tx})
}

type machineColorPort struct{ tx *sql.Tx }

func (p machineColorPort) MachinesByActivity(ctx context.Context) ([]backfill.ColorMachine, error) {
	rows, err := p.tx.QueryContext(ctx, `SELECT m.id, COALESCE(r.team_id, i.default_team_id)
		FROM machines m JOIN installation_teams i ON i.id = 1
		LEFT JOIN machine_registrations r ON r.machine_id = m.id
		ORDER BY m.removed_at IS NOT NULL,
			EXISTS (SELECT 1 FROM harness_connections c WHERE c.machine_id = m.id AND c.active) DESC, m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ms []backfill.ColorMachine
	for rows.Next() {
		var m backfill.ColorMachine
		if err := rows.Scan(&m.ID, &m.TeamID); err != nil {
			return nil, err
		}
		ms = append(ms, m)
	}
	return ms, rows.Err()
}

func (p machineColorPort) SetAutoColor(ctx context.Context, id int64, color string) error {
	_, err := p.tx.ExecContext(ctx, `UPDATE machines SET auto_color = $1 WHERE id = $2`, color, id)
	return err
}
