package serve

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/rollout"
)

// RunTeams is Run with Teams v1 selected, for external serve tests only.
func RunTeams(ctx context.Context, o Options) error {
	return run(ctx, o, rollout.EnableTeams())
}

// Teams reports the Teams v1 selection the server composed with.
func (r Ready) Teams() rollout.Teams { return r.teams }
