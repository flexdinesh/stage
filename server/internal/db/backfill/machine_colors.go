package backfill

import "context"

var MachineColors = Step{Version: 90, Name: "assign_machine_colors"}

type ColorMachine struct {
	ID, TeamID int64
}

type MachineColorPort interface {
	// MachinesByActivity lists connected machines first, then idle machines,
	// then removed ones, in ascending ID order within each group.
	MachinesByActivity(context.Context) ([]ColorMachine, error)
	SetAutoColor(ctx context.Context, id int64, color string) error
}

// AssignMachineColors gives each team's connected machines first choice.
// Keep this migration's palette fixed even if new registrations change.
func AssignMachineColors(ctx context.Context, p MachineColorPort) error {
	ms, err := p.MachinesByActivity(ctx)
	if err != nil {
		return err
	}
	palette := [...]string{"violet", "copper", "berry", "denim"}
	next := make(map[int64]int)
	for _, m := range ms {
		color := palette[next[m.TeamID]%len(palette)]
		if err := p.SetAutoColor(ctx, m.ID, color); err != nil {
			return err
		}
		next[m.TeamID]++
	}
	return nil
}
