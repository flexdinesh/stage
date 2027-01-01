package machine

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// ProposalPin is transient evidence of continuity, never a caller credential.
// A reinstall invalidates pending decisions even if the session ID survived.
type ProposalPin struct {
	install                      uint64
	identity, project, execution string
}

func (l *Local) proposalAdapter(id int64) (execution.Adapter, uint64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.adapters[id], l.installs[id]
}

// ProposalSession reads only the authorized session. Keep prompts, command,
// owner input and adapter diagnostics out of this exchange.
func (c *Connections) ProposalSession(ctx context.Context, machineID int64, ref execution.SessionRef) (ProposalPin, bool) {
	m, ok := c.set.Get(machineID)
	if !ok || machineID != c.set.DefaultID() || !m.Online() || ctx.Err() != nil {
		return ProposalPin{}, false
	}
	// Only an in-process installation can pin this source. Never fall back
	// to the default adapter when a worker owns the connection.
	local, ok := m.(interface {
		proposalAdapter(int64) (execution.Adapter, uint64)
	})
	if !ok {
		return ProposalPin{}, false
	}
	id, err := c.store.ConnectionMachine(ref.ConnectionID)
	if err != nil || id != machineID {
		return ProposalPin{}, false
	}
	d, ok := c.Descriptor(c.store.Harness(ref.ConnectionID))
	if !ok || !m.Allows(d).Available {
		return ProposalPin{}, false
	}
	a, install := local.proposalAdapter(ref.ConnectionID)
	source, ok := execution.As[execution.SecretProposalSource](a)
	if !ok || !source.SecretProposals(ref).Available {
		return ProposalPin{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	h := a.Health(ctx)
	if !h.Available {
		return ProposalPin{}, false
	}
	o, err := a.Observe(execution.WithSessionReadMode(ctx, execution.SessionReadProposal), ref)
	if err != nil || ctx.Err() != nil || o.Valid() != nil || o.Session != ref || !o.Active ||
		o.Closed != nil || o.Archived || o.Child || o.Parent != nil || c.harnesses.Refusal(d.Kind, o.Origin) != nil {
		return ProposalPin{}, false
	}
	_, current := local.proposalAdapter(ref.ConnectionID)
	return ProposalPin{install, h.Identity, o.Project, o.ExecutionID}, current == install
}
