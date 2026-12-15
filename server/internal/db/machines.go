package db

import (
	"context"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type Machine = store.Machine

// GetMachine reads a machine.
func (s *Store) GetMachine(ctx context.Context, id int64) (Machine, error) {
	return read(ctx, s, func(tx store.Tx) (Machine, error) { return tx.Machines().Get(ctx, id) })
}

// The presets migration 0092 allows. Their values are the app's (DESIGN.md).
var machineColors = []string{
	"violet", "copper", "berry", "denim", "coral", "amber",
	"lime", "fern", "mint", "lagoon", "sky", "orchid",
}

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
// OKLab distances between DESIGN.md's edge colors, rounded to hundredths.
func nextMachineColor(colors []string) string {
	distance := [...][12]int{
		{0, 20, 15, 11, 20, 27, 29, 27, 22, 19, 15, 11},
		{20, 0, 12, 25, 10, 10, 17, 20, 23, 22, 20, 22},
		{15, 12, 0, 24, 9, 24, 28, 31, 29, 28, 22, 13},
		{11, 25, 24, 0, 30, 31, 33, 28, 24, 17, 9, 21},
		{20, 10, 9, 30, 0, 18, 22, 27, 24, 28, 27, 16},
		{27, 10, 24, 31, 18, 0, 9, 15, 15, 20, 22, 26},
		{29, 17, 28, 33, 22, 9, 0, 13, 13, 20, 21, 30},
		{27, 20, 31, 28, 27, 15, 13, 0, 9, 11, 19, 30},
		{22, 23, 29, 24, 24, 15, 13, 9, 0, 9, 12, 22},
		{19, 22, 28, 17, 28, 20, 20, 11, 9, 0, 10, 25},
		{15, 20, 22, 9, 27, 22, 21, 19, 12, 10, 0, 24},
		{11, 22, 13, 21, 16, 26, 30, 30, 22, 25, 24, 0},
	}
	var usage [12]int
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
		return Invalid("A machine color must be %s or auto.", strings.Join(machineColors, ", "))
	}
	set, err := write(ctx, s, func(tx store.Tx) (bool, error) {
		return tx.Machines().SetColorOverride(ctx, id, color)
	})
	if err == nil && !set {
		return ErrNotFound
	}
	return err
}
