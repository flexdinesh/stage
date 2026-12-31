package remote

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

var _ execution.SessionLister = (*Adapter)(nil)

// ActiveSessions lists the harness's active sessions through the worker's
// adapter.
func (a *Adapter) ActiveSessions(ctx context.Context) (execution.ActiveSessions, error) {
	var out execution.ActiveSessions
	err := callTrait[execution.SessionLister](ctx, a, KindSessionList, nil, &out)
	return out, err
}

// listSessions is the worker side of adapter.sessionList.
func listSessions(ctx context.Context, a execution.Adapter, _ workerchan.Envelope, _ workerchan.Upcall) (any, error) {
	lister, ok := execution.As[execution.SessionLister](a)
	if !ok {
		return nil, unsupported("listing active sessions")
	}
	out, err := lister.ActiveSessions(ctx)
	if err != nil {
		return nil, err
	}
	return out.Bounded(), nil
}
