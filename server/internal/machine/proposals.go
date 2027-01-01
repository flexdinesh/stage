package machine

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// ProposalPin is transient evidence of continuity, never a caller credential.
// A reinstall invalidates pending decisions even if the session ID survived.
type ProposalPin [32]byte

func (l *Local) proposalAdapter(id int64) (execution.Adapter, uint64) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.adapters[id], l.installs[id]
}

// ProposalSession reads only the authorized session. Keep prompts, command,
// owner input and adapter diagnostics out of this exchange.
func (c *Connections) ProposalSession(ctx context.Context, machineID int64, ref execution.SessionRef) (ProposalPin, bool) {
	m, ok := c.set.Get(machineID)
	if !ok || c.harnesses == nil || machineID != c.set.DefaultID() || !m.Online() || ctx.Err() != nil {
		return ProposalPin{}, false
	}
	// Only an in-process installation can pin this source. Never fall back
	// to the default adapter when a worker owns the connection.
	local, ok := m.(interface {
		Probe(context.Context, execution.SessionRef, *harness.Registry, string) (ProposalPin, bool)
	})
	if !ok {
		return ProposalPin{}, false
	}
	id, err := c.store.ConnectionMachine(ref.ConnectionID)
	if err != nil || id != machineID {
		return ProposalPin{}, false
	}
	return local.Probe(ctx, ref, c.harnesses, c.store.Harness(ref.ConnectionID))
}

// Probe checks the adapter on its own host, returning only a continuity digest.
func (l *Local) Probe(ctx context.Context, ref execution.SessionRef, registry *harness.Registry, kind string) (ProposalPin, bool) {
	d, ok := registry.Lookup(kind)
	if !ok || !l.Allows(d).Available {
		return ProposalPin{}, false
	}
	a, install := l.proposalAdapter(ref.ConnectionID)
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
		o.Closed != nil || o.Archived || o.Child || o.Parent != nil || registry.Refusal(kind, o.Origin) != nil {
		return ProposalPin{}, false
	}
	_, current := l.proposalAdapter(ref.ConnectionID)
	evidence, err := json.Marshal([]any{install, h.Identity, o.Project, o.ExecutionID})
	return sha256.Sum256(evidence), err == nil && current == install
}
