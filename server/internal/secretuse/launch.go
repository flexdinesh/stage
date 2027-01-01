package secretuse

import (
	"context"
	"sync/atomic"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// RequestSource is a local adapter with a private root-run dispatch channel.
// The returned launcher is for one fresh launch only. It must preserve the
// normal checkpoint protocol, never storing or replaying attach. There is
// deliberately no worker trait, session lookup or attach-on-resume operation.
type RequestSource interface {
	WithSecretRequests(attach Attach) execution.Launcher
}

// Attach is called from the trusted dispatcher after launch confirmation.
// The adapter must authenticate the origin of every call before using Agent.
// Cancel the channel context on run end or disconnect, including reconnect
// to the same session. Never use the short-lived Launch RPC context here.
type Attach func(channel context.Context, root RootRun) (Agent, error)

// RootRun is private adapter evidence, never decoded from tool arguments.
// ExecutionID identifies the particular execution within the session.
type RootRun struct {
	Session     execution.SessionRef `json:"-"`
	ExecutionID string               `json:"-"`
	Sandbox     string               `json:"-"`
	Root        bool                 `json:"-"`
}

// ForLaunch prepares a single-use dispatcher for the authorized attempt.
// current must be a fast, concurrency-safe snapshot pinned to that attempt.
// Only the external session and execution IDs may be unknown at preflight.
// Report false on lost access, a stop, a stale registration or uncertainty.
// The caller must also cancel lifetime immediately on invalidation,
// including while idle. Only the trusted broker receives the owner endpoint.
func ForLaunch(lifetime context.Context, a execution.Adapter, features execution.Capabilities,
	current func() (Scope, bool), target Target, owner func(Owner)) (execution.Launcher, error) {
	source, ok := execution.As[RequestSource](a)
	if !ok || !features.Operations[execution.OpLaunch].Available || !features.SecretRequests.Available ||
		lifetime.Done() == nil || lifetime.Err() != nil || current == nil || owner == nil {
		return nil, ErrUnavailable
	}
	pin, authorized := current()
	if !authorized || !pin.eligible(target) {
		return nil, ErrUnavailable
	}
	var used atomic.Bool
	launcher := source.WithSecretRequests(func(channel context.Context, root RootRun) (Agent, error) {
		if used.Swap(true) || !root.Root || root.ExecutionID == "" ||
			channel.Done() == nil || channel.Err() != nil || lifetime.Err() != nil {
			return Agent{}, ErrUnavailable
		}
		launch, live := current()
		if pin.Session.ExternalSessionID == "" {
			pin.Session.ExternalSessionID = root.Session.ExternalSessionID
		}
		if pin.ExecutionID == "" {
			pin.ExecutionID = root.ExecutionID
		}
		if !live || launch != pin || launch.Session != root.Session ||
			launch.ExecutionID != root.ExecutionID || launch.Sandbox != root.Sandbox {
			return Agent{}, ErrUnavailable
		}
		agent, endpoint, err := bindRun(lifetime, launch, target, func() bool {
			now, live := current()
			return live && now == launch && channel.Err() == nil
		})
		if err != nil {
			return Agent{}, err
		}
		stop := context.AfterFunc(channel, agent.run.revoke)
		context.AfterFunc(agent.run.ctx, func() { stop() })
		owner(endpoint)
		return agent, nil
	})
	if launcher == nil {
		used.Store(true)
		return nil, ErrUnavailable
	}
	return launcher, nil
}
