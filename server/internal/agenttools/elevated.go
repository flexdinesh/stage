package agenttools

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// RequestElevatedArgs is request_elevated_command.
type RequestElevatedArgs struct {
	CallerArgs
	Command     []string `json:"command" jsonschema:"the exact program and its arguments, without sudo. No shell: for pipes or && pass sh, -c and the script"`
	AsUser      bool     `json:"asUser,omitempty" jsonschema:"run as the user instead of root, for programs that call sudo themselves (brew, yay, a script). The user answers their password prompt"`
	Dir         string   `json:"dir,omitempty" jsonschema:"absolute working directory on the session's machine; default the user's home"`
	Reason      string   `json:"reason" jsonschema:"why, for the user who approves it. Never a secret"`
	RequestID   string   `json:"requestId,omitempty" jsonschema:"fresh UUID to make a retry return the first request"`
	WaitSeconds int      `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

// GetElevatedArgs is get_elevated_command.
type GetElevatedArgs struct {
	CallerArgs
	ID          string `json:"id" jsonschema:"id from request_elevated_command"`
	WaitSeconds int    `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

func (o *Ops) elevatedCaller(ctx context.Context, a CallerArgs) (*contract.SessionRef, error) {
	c, err := o.caller(ctx, a)
	if err != nil {
		return nil, err
	}
	if c.Session == nil {
		return nil, errors.New("session_unavailable: only the session of a Stage task can ask for a command; supply the current caller session")
	}
	return c.Session, nil
}

// RequestElevated asks the user to approve a command and waits briefly.
func (o *Ops) RequestElevated(ctx context.Context, a RequestElevatedArgs) (client.ElevatedStatus, error) {
	c, err := o.elevatedCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.ElevatedStatus{}, err
	}
	if a.RequestID == "" {
		a.RequestID = uuid.NewString()
	}
	if a.Command == nil {
		a.Command = []string{}
	}
	st, err := o.Client.RequestElevated(ctx, c, client.ElevatedRequest{RequestID: a.RequestID, Command: a.Command, Root: !a.AsUser, Dir: a.Dir, Reason: a.Reason})
	if err != nil || a.WaitSeconds <= 0 || st.Ended() {
		return st, err
	}
	return o.Client.ElevatedStatus(ctx, c, st.ID, min(a.WaitSeconds, 25))
}

// GetElevated reads a command's state and output.
func (o *Ops) GetElevated(ctx context.Context, a GetElevatedArgs) (client.ElevatedStatus, error) {
	c, err := o.elevatedCaller(ctx, a.CallerArgs)
	if err != nil {
		return client.ElevatedStatus{}, err
	}
	return o.Client.ElevatedStatus(ctx, c, a.ID, min(max(a.WaitSeconds, 0), 25))
}
