package db

import (
	"context"
	"slices"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type Machine = store.Machine

// GetMachine reads a machine.
func (s *Store) GetMachine(ctx context.Context, id int64) (Machine, error) {
	return read(ctx, s, func(tx store.Tx) (Machine, error) { return tx.Machines().Get(ctx, id) })
}

var machineColors = []string{"violet", "copper", "berry", "denim"}

// insertMachine assigns a color only on first registration. The personal
// pairing and enrollment paths use the default team's registrations.
func insertMachine(ctx context.Context, tx store.Tx, teamID int64, label string, createdBy int64, version, fingerprint string) (int64, error) {
	if teamID == 0 {
		team, err := tx.Access().DefaultTeam(ctx)
		if err != nil {
			return 0, err
		}
		teamID = team.ID
	}
	m := tx.Machines()
	colors, err := m.ColorsForUpdate(ctx, teamID)
	if err != nil {
		return 0, err
	}
	return m.InsertMachine(ctx, label, createdBy, version, fingerprint, nextMachineColor(colors))
}

// Prefer the least-used preset. Among unused presets, maximize distance
// to the nearest existing color, including after manual changes.
// Distances in machineColors order are the smaller of the light and dark
// OKLab distances from DESIGN.md's swatches, rounded to hundredths.
func nextMachineColor(colors []string) string {
	distance := [...][4]int{
		{0, 22, 16, 18},
		{22, 0, 19, 31},
		{16, 19, 0, 25},
		{18, 31, 25, 0},
	}
	var usage [4]int
	for _, color := range colors {
		if i := slices.Index(machineColors, color); i >= 0 {
			usage[i]++
		}
	}
	pick, best := 0, -1
	for i, count := range usage {
		nearest := 100
		for j, used := range usage {
			if used > 0 {
				nearest = min(nearest, distance[i][j])
			}
		}
		if count < usage[pick] || (count == usage[pick] && nearest > best) {
			pick, best = i, nearest
		}
	}
	return machineColors[pick]
}

// SetMachineColor overrides a machine's color. "auto" restores the preset
// assigned at registration, even if another machine now uses it.
func (s *Store) SetMachineColor(ctx context.Context, id int64, color string) error {
	if color == "auto" {
		color = ""
	} else if !slices.Contains(machineColors, color) {
		return Invalid("A machine color must be violet, copper, berry, denim or auto.")
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		return tx.Machines().SetColorOverride(ctx, id, color)
	})
	if err == nil && !set {
		return ErrNotFound
	}
	return err
}
