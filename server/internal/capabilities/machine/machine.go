// Package machine is the machine capability (docs/reference/machine.md):
// where work runs and what has room for more. Pairing, updating and the rest
// of a machine's administration is the server's own `stage machine` command.
package machine

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares machine.
var Capability = capability.Capability{
	Name:    "machine",
	Aliases: []string{"machines"},
	Summary: "where work runs and what has room for more",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "list", Effect: capability.Read,
			Route: "GET /api/machines", Formerly: []string{"list_machines"}, Handler: capability.Handle(List),
			Description: "List machines that run harnesses (local first): status, version, os (macos, linux or other; null unknown), load (level ok: has room; busy: full but keeping up; overloaded: work is stalling; unknown), busy (why it is busy, null when it is not) and their connections. To choose where work goes use machine_capacity.",
		},
		{
			Verb: "show", Effect: capability.Read,
			Route: "GET /api/machines/{id}", Formerly: []string{"get_machine"}, Handler: capability.Handle(Show),
			Description: "Read a machine by id.",
		},
		{
			Verb: "capacity", Effect: capability.Read,
			Route: "GET /api/capacity", Formerly: []string{"get_capacity"}, Handler: capability.Handle(Capacity),
			Description: "What each machine can take now: os, online, busy with why, runs and runLimit, harness connections and projects. With project: usable says which machines can run it (unusable says why not) and harnesses gives the connectionId and workspaceId to create tasks there. here is your machine. Call it before you plan tasks or a tree across machines, and again before each batch you start.",
		},
	},
}

// ListOut is machine_list.
type ListOut struct {
	Machines []client.Machine `json:"machines"`
}

func List(ctx context.Context, api *capability.API, _ struct{}) (ListOut, error) {
	ms, err := api.Client.Machines(ctx)
	if ms == nil {
		ms = []client.Machine{}
	}
	return ListOut{Machines: ms}, err
}

// IDArgs names one machine.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"machine id from machine_list"`
}

func Show(ctx context.Context, api *capability.API, a IDArgs) (client.Machine, error) {
	return api.Client.Machine(ctx, a.ID)
}

// CapacityArgs is machine_capacity.
type CapacityArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title: only machines that can run it are usable, with the connectionId and workspaceId to create tasks there; omitted = every machine with its projects"`
}

// Capacity is what each machine can take now.
func Capacity(ctx context.Context, api *capability.API, a CapacityArgs) (contract.Capacity, error) {
	var project int64
	if strings.TrimSpace(a.Project) != "" {
		p, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return contract.Capacity{}, err
		}
		project = p.ID
	}
	return api.Client.Capacity(ctx, project)
}
