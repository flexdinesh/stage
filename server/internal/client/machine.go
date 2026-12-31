package client

import (
	"context"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Machine is an entry of GET /api/machines (docs/api.md "Machines").
type Machine struct {
	ID           int64      `json:"id"`
	Label        string     `json:"label"`
	Kind         string     `json:"kind"` // local | remote
	Online       bool       `json:"online"`
	Status       string     `json:"status"` // online | offline | negotiating | needs_update
	StatusReason string     `json:"statusReason,omitempty"`
	LastSeenAt   *time.Time `json:"lastSeenAt"`
	Version      *string    `json:"version"`
	OS           *string    `json:"os"`         // macos, linux or other; nil unknown
	Distro       *string    `json:"distro"`     // os-release ID; nil unknown or not Linux
	FormFactor   *string    `json:"formFactor"` // laptop, desktop or server; nil unknown
	CreatedBy    int64      `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	Connections  []struct {
		ID      int64  `json:"id"`
		Harness string `json:"harness"`
		Label   string `json:"label"`
	} `json:"connections"`
	Build  *MachineBuild  `json:"build"`
	Update *MachineUpdate `json:"update"`
	Load   *MachineLoad   `json:"load,omitempty"` // nil: a server that reports none
	// Busy says why it is busy: at its run limit, or loaded (nil: it is not).
	Busy     *string `json:"busy,omitempty"`
	RunLimit *int    `json:"runLimit,omitempty"` // runs that hold back Auto starts (nil: no limit)
}

// MachineLoad is how loaded a machine is: whether it has room for work.
type MachineLoad struct {
	Level         string `json:"level"`                   // ok (has room) | busy (full, keeping up) | overloaded (work is stalling) | unknown
	UnknownReason string `json:"unknownReason,omitempty"` // offline | collecting | unsupported
	Reasons       []struct {
		Resource string    `json:"resource"` // cpu | memory | disk
		Level    string    `json:"level"`
		Message  string    `json:"message"`
		Since    time.Time `json:"since"`
	} `json:"reasons,omitempty"` // worst first
	SampledAt *time.Time `json:"sampledAt,omitempty"`
	CPU       *struct {
		UsedPercent  float64  `json:"usedPercent"`
		Cores        float64  `json:"cores"`
		LoadPerCore  *float64 `json:"loadPerCore,omitempty"`
		StallPercent *float64 `json:"stallPercent,omitempty"`
	} `json:"cpu,omitempty"`
	Memory *struct {
		TotalBytes     uint64   `json:"totalBytes"`
		AvailableBytes uint64   `json:"availableBytes"`
		Limited        bool     `json:"limited,omitempty"`
		StallPercent   *float64 `json:"stallPercent,omitempty"`
		Pressure       string   `json:"pressure,omitempty"`
	} `json:"memory,omitempty"`
	Disk *struct {
		TotalBytes uint64 `json:"totalBytes"`
		FreeBytes  uint64 `json:"freeBytes"`
	} `json:"disk,omitempty"`
	ActiveRuns *int `json:"activeRuns,omitempty"` // omitted when the machine is someone else's
}

// MachineBuild is the build a machine runs.
type MachineBuild struct {
	Identity  string `json:"identity"`
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	Channel   string `json:"channel"` // stable | dev
	Mode      string `json:"mode"`
	Updatable bool   `json:"updatable"`
	Reason    string `json:"reason,omitempty"`
}

// MachineUpdate is a remote machine's update state.
type MachineUpdate struct {
	Policy string  `json:"policy"` // off | notify | auto
	Status string  `json:"status"` // up_to_date | behind | ahead | diverged | unsupported | unknown
	Target *string `json:"target"`
	Reason string  `json:"reason,omitempty"`
	Last   *struct {
		Target     string     `json:"target"`
		State      string     `json:"state"` // running | succeeded | failed | rolled_back
		StartedAt  time.Time  `json:"startedAt"`
		FinishedAt *time.Time `json:"finishedAt,omitempty"`
		Exit       int        `json:"exit"`
		Message    string     `json:"message,omitempty"`
	} `json:"last"`
	// Problem keeps a behind worker from Target (nil: none known).
	Problem *struct {
		Summary string `json:"summary"`
		Message string `json:"message"`
		Fix     string `json:"fix,omitempty"`
		Command string `json:"command,omitempty"`
	} `json:"problem,omitempty"`
	// Retry is Stage's next own try (nil: the problem needs the user).
	Retry *struct {
		At       time.Time `json:"at"`
		Attempt  int       `json:"attempt"`
		Attempts int       `json:"attempts"`
	} `json:"retry,omitempty"`
}

// Pairing is POST /api/machines/pairings.
type Pairing struct {
	Code      string    `json:"code"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expiresAt"`
	Link      string    `json:"link"`
	Command   string    `json:"command"`
}

func machinePath(id int64) string { return "/api/machines/" + strconv.FormatInt(id, 10) }

// Machines lists the machines that run harnesses for this server.
func (c *Client) Machines(ctx context.Context) ([]Machine, error) {
	var out struct {
		Machines []Machine `json:"machines"`
	}
	err := c.do(ctx, "GET", "/api/machines", nil, &out)
	return out.Machines, err
}

// Capacity reads what each machine can take now, for project (0: any).
func (c *Client) Capacity(ctx context.Context, project int64) (contract.Capacity, error) {
	path := "/api/capacity"
	if project != 0 {
		path += "?projectId=" + strconv.FormatInt(project, 10)
	}
	var out contract.Capacity
	err := c.do(ctx, "GET", path, nil, &out)
	return out, err
}

// Machine reads one machine.
func (c *Client) Machine(ctx context.Context, id int64) (Machine, error) {
	var out Machine
	err := c.do(ctx, "GET", machinePath(id), nil, &out)
	return out, err
}

// RenameMachine sets a machine's label.
func (c *Client) RenameMachine(ctx context.Context, id int64, label string) (Machine, error) {
	var out Machine
	err := c.do(ctx, "PATCH", machinePath(id), map[string]string{"label": label}, &out)
	return out, err
}

// SetMachineUpdatePolicy sets a remote machine's update policy (off,
// notify or auto).
func (c *Client) SetMachineUpdatePolicy(ctx context.Context, id int64, policy string) (Machine, error) {
	var out Machine
	err := c.do(ctx, "PATCH", machinePath(id), map[string]string{"updatePolicy": policy}, &out)
	return out, err
}

// UpdateMachine asks a remote machine's worker to update to to (empty:
// the main server's build). It returns the target sent.
func (c *Client) UpdateMachine(ctx context.Context, id int64, to string, check bool) (string, error) {
	var out struct {
		Target string `json:"target"`
	}
	err := c.do(ctx, "POST", machinePath(id)+"/update", map[string]any{"to": to, "check": check}, &out)
	return out.Target, err
}

// RemoveMachine removes a remote machine and revokes its token.
func (c *Client) RemoveMachine(ctx context.Context, id int64) error {
	return c.do(ctx, "DELETE", machinePath(id), nil, nil)
}

// PairMachine creates a one-time pairing code (label optional).
func (c *Client) PairMachine(ctx context.Context, label string) (Pairing, error) {
	var out Pairing
	err := c.do(ctx, "POST", "/api/machines/pairings", map[string]string{"label": label}, &out)
	return out, err
}

// RepairMachine creates a one-time pairing code that brings removed machine
// id back on join (label optional renames it).
func (c *Client) RepairMachine(ctx context.Context, id int64, label string) (Pairing, error) {
	var out Pairing
	err := c.do(ctx, "POST", "/api/machines/pairings", map[string]any{"label": label, "machineId": id}, &out)
	return out, err
}

// RemovedMachine is an entry of GET /api/machines/removed.
type RemovedMachine struct {
	ID         int64      `json:"id"`
	Label      string     `json:"label"`
	OS         string     `json:"os"`
	LastSeenAt *time.Time `json:"lastSeenAt"`
	RemovedAt  time.Time  `json:"removedAt"`
}

// RemovedMachines lists removed machines a pairing code can re-pair.
func (c *Client) RemovedMachines(ctx context.Context) ([]RemovedMachine, error) {
	var out struct {
		Machines []RemovedMachine `json:"machines"`
	}
	err := c.do(ctx, "GET", "/api/machines/removed", nil, &out)
	return out.Machines, err
}

// Ping is POST /api/machines/{id}/ping.
type Ping struct {
	MachineID int64  `json:"machineId"`
	LatencyMs int64  `json:"latencyMs"`
	Version   string `json:"version"`
}

// PingMachine round-trips through a machine's worker channel.
func (c *Client) PingMachine(ctx context.Context, id int64) (Ping, error) {
	var out Ping
	err := c.do(ctx, "POST", machinePath(id)+"/ping", nil, &out)
	return out, err
}

// EnrollmentKey is an entry of GET /api/machines/enrollment-keys (ADR 0034).
type EnrollmentKey struct {
	ID           int64      `json:"id"`
	Label        string     `json:"label"`
	CreatedBy    int64      `json:"createdBy"`
	CreatedAt    time.Time  `json:"createdAt"`
	ExpiresAt    *time.Time `json:"expiresAt"`
	MaxUses      *int64     `json:"maxUses"`
	Uses         int64      `json:"uses"`
	UpdatePolicy string     `json:"updatePolicy"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	Expired      bool       `json:"expired"`
}

// NewEnrollmentKey is POST /api/machines/enrollment-keys: Key is shown only
// here.
type NewEnrollmentKey struct {
	EnrollmentKey
	Key     string `json:"key"`
	URL     string `json:"url"`
	Command string `json:"command"`
	CLI     string `json:"cli"`
	Install string `json:"install"`
}

// EnrollmentKeyInput creates an enrollment key; nil and "" keep defaults.
type EnrollmentKeyInput struct {
	Label        string     `json:"label,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	MaxUses      *int64     `json:"maxUses,omitempty"`
	UpdatePolicy string     `json:"updatePolicy,omitempty"`
}

// CreateEnrollmentKey creates an enrollment key.
func (c *Client) CreateEnrollmentKey(ctx context.Context, in EnrollmentKeyInput) (NewEnrollmentKey, error) {
	var out NewEnrollmentKey
	err := c.do(ctx, "POST", "/api/machines/enrollment-keys", in, &out)
	return out, err
}

// EnrollmentKeys lists enrollment keys, newest first.
func (c *Client) EnrollmentKeys(ctx context.Context) ([]EnrollmentKey, error) {
	var out struct {
		Keys []EnrollmentKey `json:"keys"`
	}
	err := c.do(ctx, "GET", "/api/machines/enrollment-keys", nil, &out)
	return out.Keys, err
}

// RevokeEnrollmentKey revokes an enrollment key.
func (c *Client) RevokeEnrollmentKey(ctx context.Context, id int64) error {
	return c.do(ctx, "DELETE", "/api/machines/enrollment-keys/"+strconv.FormatInt(id, 10), nil, nil)
}
