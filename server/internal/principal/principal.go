// Package principal describes an actor admitted by a Stage boundary.
// Transport hints and legacy creator IDs are independent of authorization.
package principal

import "context"

// ToolTransportHeader describes an agent tool request in personal mode.
// Shared access derives its actor from admitted credentials and transport.
const ToolTransportHeader = "Stage-Tool-Transport"

// AgentTokenPrefix marks a wire bearer for an agent audience only.
const AgentTokenPrefix = "stage_agent_"

// AgentCredentialHeader carries a team-bound agent credential (with
// AgentTokenPrefix) to a Teams v1 private agent socket: the owner-private
// agent socket or a worker's private gateway socket, which keep their own
// machine proof (#902). Those sockets refuse Authorization.
const AgentCredentialHeader = "Stage-Agent-Credential"

type Kind uint8

const (
	Public Kind = iota
	Personal
	Human
	Admin
	Agent
	Machine
	System
	Owner
)

type Actor struct {
	Kind      Kind
	AccountID int64
	MachineID int64
	// InitiatorID is set when a named person directly invokes an agent operation.
	InitiatorID int64
}

func (a Actor) IsHuman() bool { return a.Kind == Human || a.Kind == Admin }

type actorKey struct{}

func With(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

func From(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}
