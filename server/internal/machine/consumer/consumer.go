// Package consumer binds one operator-selected program to the main machine.
// No worker operation, PATH lookup or agent-supplied launch parameters.
package consumer

import (
	"context"
	"errors"
	"io"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/flexdinesh/stage/server/internal/secretuse"
)

// New reads only public operator configuration. Errors are safe for the
// startup log. Never include parser diagnostics, arguments or OS errors.
func New(local *machine.Local, shared bool, raw string) (secretuse.Provider, error) {
	if local.ID() != db.LocalMachine {
		return nil, errors.New("requires the main machine")
	}
	policy, err := program.LocalPolicy(raw, shared)
	if err != nil {
		return nil, err
	}
	p, err := program.Open(local, policy)
	if err != nil {
		return nil, err
	}
	target := secretuse.HostTarget{ID: program.ID(raw), Command: p.Command, Run: func(ctx context.Context, in io.Reader) secretuse.State { return secretuse.State(p.Run(ctx, in)) }}
	return func(ctx context.Context, r db.HostRun) (secretuse.HostTarget, bool) {
		if ctx.Err() != nil || r.MachineID != local.ID() || r.ProjectID != p.Project || r.Personal == shared ||
			shared && (r.Owner.TeamID != p.Team || r.Owner.InitiatorUserID != p.Account) ||
			!p.Current() {
			return secretuse.HostTarget{}, false
		}
		return target, true
	}, nil
}
