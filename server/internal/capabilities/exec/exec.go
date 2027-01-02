// Package exec is the exec capability (docs/reference/exec.md, ADR 0048): one
// exact command that a person approves and answers in Stage.
package exec

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Capability declares exec.
var Capability = capability.Capability{
	Name:    "exec",
	Summary: "run one command the user approves, as root or as the user",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "run", Effect: capability.Write, Runner: true,
			Route: "POST /api/elevated", Formerly: []string{"request_elevated_command"}, FormerInput: capability.Translate(formerRun), Handler: capability.Handle(Run),
			Description: "Ask the user in Stage to run one exact command, on this session's machine or another one (machineId, from machine_list) you may use. Use it for a command that needs root (root true: installing a package, editing a system file), one that asks for a password (without root for a program that calls sudo itself), or one the user must approve. Not for ordinary commands you can run in your own shell. The user reads the command, types the password and answers anything it asks; you never see or send a password. Waits up to 25 seconds. Still pending? Poll exec_status, or end your turn: Stage messages this session when the command ended. One at a time per run, so several machines go one after another.",
		},
		{
			Verb: "status", Effect: capability.Read, Runner: true,
			Route: "GET /api/elevated/{id}", Formerly: []string{"get_elevated_command"}, Handler: capability.Handle(Status),
			Description: "Machine, state, exit code and the end of the output of a command from exec_run: pending (approval), running, asking (the user must reply), succeeded, failed, denied, expired, stopped or lost. Never repeat a denied or lost command unasked.",
		},
	},
}

// RunArgs is exec_run.
type RunArgs struct {
	capability.CallerArgs
	Command     []string `json:"command" jsonschema:"the exact program and its arguments, without sudo. No shell: for pipes or && pass sh, -c and the script"`
	Root        bool     `json:"root,omitempty" jsonschema:"run as root. Default false: as the user, also for programs that call sudo themselves (brew, yay, a script); the user answers their password prompt"`
	MachineID   *int64   `json:"machineId,omitempty" jsonschema:"machine id from machine_list; omitted = this session's machine"`
	Dir         string   `json:"dir,omitempty" jsonschema:"absolute working directory on that machine; default its user's home"`
	Reason      string   `json:"reason" jsonschema:"why, for the user who approves it. Never a secret"`
	RequestID   string   `json:"requestId,omitempty" jsonschema:"fresh UUID to make a retry return the first request"`
	WaitSeconds int      `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

// formerRunArgs is request_elevated_command: as root unless asUser.
type formerRunArgs struct {
	capability.CallerArgs
	Command     []string `json:"command"`
	AsUser      bool     `json:"asUser,omitempty"`
	Dir         string   `json:"dir,omitempty"`
	Reason      string   `json:"reason"`
	RequestID   string   `json:"requestId,omitempty"`
	WaitSeconds int      `json:"waitSeconds,omitempty"`
}

func formerRun(a formerRunArgs) RunArgs {
	return RunArgs{
		CallerArgs: a.CallerArgs, Command: a.Command, Root: !a.AsUser,
		Dir: a.Dir, Reason: a.Reason, RequestID: a.RequestID, WaitSeconds: a.WaitSeconds,
	}
}

func caller(ctx context.Context, api *capability.API, a capability.CallerArgs) (*contract.SessionRef, error) {
	c, _, err := api.ResolveCaller(ctx, a)
	if err != nil {
		return nil, err
	}
	if c.Session == nil {
		return nil, errors.New("session_unavailable: only the session of a Stage task can ask for a command; supply the current caller session")
	}
	return c.Session, nil
}

// Run asks the user to approve a command and waits briefly.
func Run(ctx context.Context, api *capability.API, a RunArgs) (client.ElevatedStatus, error) {
	c, err := caller(ctx, api, a.CallerArgs)
	if err != nil {
		return client.ElevatedStatus{}, err
	}
	if a.RequestID == "" {
		a.RequestID = uuid.NewString()
	}
	if a.Command == nil {
		a.Command = []string{}
	}
	st, err := api.Client.RequestElevated(ctx, c, client.ElevatedRequest{RequestID: a.RequestID, MachineID: a.MachineID, Command: a.Command, Root: a.Root, Dir: a.Dir, Reason: a.Reason})
	var refused *client.Error
	if a.MachineID != nil && errors.As(err, &refused) && refused.Status == 400 && refused.Msg == "invalid command request" {
		// What a server from before machineId says of it.
		err = fmt.Errorf("%w. It may be too old to run commands on another machine: update the Stage server", err)
	}
	if err != nil || a.WaitSeconds <= 0 || st.Ended() {
		return st, err
	}
	return api.Client.ElevatedStatus(ctx, c, st.ID, min(a.WaitSeconds, 25))
}

// StatusArgs is exec_status.
type StatusArgs struct {
	capability.CallerArgs
	ID          string `json:"id" jsonschema:"id from exec_run"`
	WaitSeconds int    `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

// Status reads a command's state and output.
func Status(ctx context.Context, api *capability.API, a StatusArgs) (client.ElevatedStatus, error) {
	c, err := caller(ctx, api, a.CallerArgs)
	if err != nil {
		return client.ElevatedStatus{}, err
	}
	return api.Client.ElevatedStatus(ctx, c, a.ID, min(max(a.WaitSeconds, 0), 25))
}
