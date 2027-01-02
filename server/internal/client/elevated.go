package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// ElevatedRequest asks the user to run one exact command (ADR 0048).
type ElevatedRequest struct {
	RequestID string `json:"requestId"`
	// MachineID is where it runs (nil: the session's machine). Left out then,
	// and refused by a server that does not know it.
	MachineID *int64   `json:"machineId,omitempty"`
	Command   []string `json:"command"`
	Root      bool     `json:"root"`
	Dir       string   `json:"dir"`
	Reason    string   `json:"reason"`
}

// ElevatedStatus is where it stands. Output is the end of what it printed.
type ElevatedStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
	// Where it runs.
	MachineID    int64     `json:"machineId"`
	MachineLabel string    `json:"machineLabel"`
	Command      string    `json:"command"`
	ExitCode     *int      `json:"exitCode,omitempty"`
	Output       string    `json:"output"`
	Expires      time.Time `json:"expires"`
	Message      string    `json:"message"`
}

// Ended: the state no longer changes.
func (s ElevatedStatus) Ended() bool {
	return s.State != "pending" && s.State != "running" && s.State != "asking"
}

func (c *Client) RequestElevated(ctx context.Context, caller *contract.SessionRef, in ElevatedRequest) (ElevatedStatus, error) {
	var out ElevatedStatus
	err := c.doCaller(ctx, http.MethodPost, "/api/elevated", in, caller, &out)
	return out, err
}

// ElevatedStatus reads command id, after up to wait seconds (0 to 25) for
// a change.
func (c *Client) ElevatedStatus(ctx context.Context, caller *contract.SessionRef, id string, wait int) (ElevatedStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(wait+15)*time.Second)
	defer cancel()
	var out ElevatedStatus
	err := c.doCaller(ctx, http.MethodGet, fmt.Sprintf("/api/elevated/%s?waitSeconds=%d", url.PathEscape(id), wait), nil, caller, &out)
	return out, err
}
