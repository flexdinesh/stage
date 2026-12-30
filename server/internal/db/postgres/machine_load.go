//go:build postgres

package postgres

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type machineLoad struct{ *runner }

func (t *tx) MachineLoad() store.MachineLoad { return machineLoad{t.r} }

func (r machineLoad) Add(ctx context.Context, m store.LoadMinute) error {
	_, err := r.Exec(ctx, `INSERT INTO machine_load(machine_id,at,cpu_sum,cpu_count,cpu_peak,memory_sum,memory_count,memory_peak)
VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(machine_id,at) DO UPDATE SET
 cpu_sum=machine_load.cpu_sum+excluded.cpu_sum, cpu_count=machine_load.cpu_count+excluded.cpu_count, cpu_peak=greatest(machine_load.cpu_peak,excluded.cpu_peak),
 memory_sum=machine_load.memory_sum+excluded.memory_sum, memory_count=machine_load.memory_count+excluded.memory_count, memory_peak=greatest(machine_load.memory_peak,excluded.memory_peak)`,
		m.Machine, m.At, m.CPU.Sum, m.CPU.Count, m.CPU.Peak, m.Memory.Sum, m.Memory.Count, m.Memory.Peak)
	return err
}

func (r machineLoad) List(ctx context.Context, machine int64, from, to time.Time) ([]store.LoadMinute, error) {
	rows, err := r.Query(ctx, `SELECT machine_id,at,cpu_sum,cpu_count,cpu_peak,memory_sum,memory_count,memory_peak
FROM machine_load WHERE machine_id=$1 AND at>=$2 AND at<$3 ORDER BY at`, machine, from, to)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(row rowScanner) (store.LoadMinute, error) {
		var m store.LoadMinute
		return m, row.Scan(&m.Machine, &m.At, &m.CPU.Sum, &m.CPU.Count, &m.CPU.Peak, &m.Memory.Sum, &m.Memory.Count, &m.Memory.Peak)
	})
}

func (r machineLoad) Prune(ctx context.Context, before time.Time) error {
	_, err := r.Exec(ctx, `DELETE FROM machine_load WHERE at < $1`, before)
	return err
}
