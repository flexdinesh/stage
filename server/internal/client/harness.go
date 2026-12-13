package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// SetupField is a harness setup setting or action input (docs/api.md
// "Harness connections").
type SetupField = execution.Field

// SetupAction is a named setup operation.
type SetupAction = execution.Action

// HarnessDescriptor is one entry of GET /api/harnesses.
type HarnessDescriptor struct {
	Kind           string           `json:"kind"`
	Name           string           `json:"name"`
	LocalProcesses bool             `json:"localProcesses"`
	Sessions       harness.Sessions `json:"sessions"`
	StateReasons   []string         `json:"stateReasons"`
	Available      bool             `json:"available"`
	Reason         string           `json:"reason,omitempty"`
	Connectable    bool             `json:"connectable"`
	Attribution    struct {
		MetaKeys   []string            `json:"metaKeys"`
		Env        string              `json:"env,omitempty"`
		Precedence *harness.Precedence `json:"precedence,omitempty"`
		Origin     *harness.Origin     `json:"origin,omitempty"`
	} `json:"attribution"`
	Wraps *harness.Wraps `json:"wraps,omitempty"`
	Setup struct {
		Fields     []SetupField  `json:"fields"`
		Actions    []SetupAction `json:"actions"`
		Disconnect bool          `json:"disconnect"`
	} `json:"setup"`
}

// Harnesses is GET /api/harnesses.
type Harnesses struct {
	Machine struct {
		ID      int64  `json:"id"`
		Label   string `json:"label"`
		Profile struct {
			Kind           string `json:"kind"`
			LocalProcesses bool   `json:"localProcesses"`
		} `json:"profile"`
	} `json:"machine"`
	Harnesses []HarnessDescriptor `json:"harnesses"`
}

// Lookup finds kind.
func (h Harnesses) Lookup(kind string) (HarnessDescriptor, bool) {
	for _, d := range h.Harnesses {
		if d.Kind == kind {
			return d, true
		}
	}
	return HarnessDescriptor{}, false
}

// HarnessStatus is GET /api/harnesses/{kind}/status.
type HarnessStatus struct {
	Kind         string              `json:"kind"`
	Name         string              `json:"name"`
	ConnectionID int64               `json:"connectionId"`
	Configured   bool                `json:"configured"`
	Connected    bool                `json:"connected"`
	LastError    string              `json:"lastError,omitempty"`
	State        string              `json:"state"`
	Reason       string              `json:"reason,omitempty"`
	Phase        harness.Phase       `json:"phase"`
	Facts        []execution.Fact    `json:"facts,omitempty"`
	Fix          *harness.Fix        `json:"fix,omitempty"`
	Sync         *harness.SyncStatus `json:"sync,omitempty"`
	Fields       []struct {
		ID     string `json:"id"`
		Value  string `json:"value"`
		Set    bool   `json:"set"`
		Source string `json:"source"`
		Locked bool   `json:"locked"`
	} `json:"fields"`
	Actions []struct {
		ID        string `json:"id"`
		Available bool   `json:"available"`
		Reason    string `json:"reason,omitempty"`
	} `json:"actions"`
	// Details is the harness's own setup state (see the harness's docs).
	Details  json.RawMessage `json:"details,omitempty"`
	Replaced json.RawMessage `json:"replaced,omitempty"`
	Message  string          `json:"message,omitempty"`
	Link     string          `json:"link,omitempty"`
}

// Harnesses lists the harness kinds and this machine's profile.
func (c *Client) Harnesses(ctx context.Context) (Harnesses, error) {
	var out Harnesses
	err := c.do(ctx, "GET", c.harnesses(), nil, &out)
	return out, err
}

// harnesses is the harness setup root: this server's machine, or on a
// worker client (ForWorker) the token's own machine.
func (c *Client) harnesses() string {
	if c.harnessRoot != "" {
		return c.harnessRoot
	}
	return "/api/harnesses"
}

func (c *Client) harnessPath(kind, rest string) string {
	return c.harnesses() + "/" + url.PathEscape(kind) + rest
}

// ForWorker is a client for a worker machine's own harness setup
// (/api/worker/harnesses, ADR 0034): every request carries the machine token
// and the API version the worker routes require. Only the harness setup
// methods apply.
func ForWorker(baseURL, token string) *Client {
	c := New(baseURL)
	c.HTTP = &http.Client{Timeout: 2 * time.Minute, Transport: workerAuth{token: token, next: http.DefaultTransport}}
	c.harnessRoot = "/api/worker/harnesses"
	return c
}

// workerAuth adds a worker route's credentials to each request.
type workerAuth struct {
	token string
	next  http.RoundTripper
}

func (a workerAuth) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+a.token)
	r.Header.Set(buildinfo.APIVersionHeader, strconv.Itoa(buildinfo.APIVersion))
	return a.next.RoundTrip(r)
}

// HarnessStatus reads kind's connection setup (refreshing a stale probe).
func (c *Client) HarnessStatus(ctx context.Context, kind string) (HarnessStatus, error) {
	var out HarnessStatus
	err := c.do(ctx, "GET", c.harnessPath(kind, "/status"), nil, &out)
	return out, err
}

// MachineHarnesses is GET /api/machines/{id}/harnesses: Harnesses for that machine.
func (c *Client) MachineHarnesses(ctx context.Context, machineID int64) (Harnesses, error) {
	var out Harnesses
	err := c.do(ctx, "GET", machinePath(machineID)+"/harnesses", nil, &out)
	return out, err
}

// MachineHarnessStatus reads kind's connection setup on machineID.
func (c *Client) MachineHarnessStatus(ctx context.Context, machineID int64, kind string) (HarnessStatus, error) {
	var out HarnessStatus
	err := c.do(ctx, "GET", machinePath(machineID)+"/harnesses/"+url.PathEscape(kind)+"/status", nil, &out)
	return out, err
}

// ConfigureHarness saves settings (field id: value, nil resets).
func (c *Client) ConfigureHarness(ctx context.Context, kind string, settings map[string]any) (HarnessStatus, error) {
	var out HarnessStatus
	err := c.do(ctx, "PUT", c.harnessPath(kind, "/settings"), settings, &out)
	return out, err
}

// RunHarnessAction runs a setup action with its input.
func (c *Client) RunHarnessAction(ctx context.Context, kind, action string, input map[string]any, caller ActionCaller) (HarnessStatus, error) {
	var out HarnessStatus
	body, err := json.Marshal(input)
	if err != nil {
		return out, err
	}
	err = c.actionRequest(ctx, "POST", c.harnessPath(kind, "/actions/"+url.PathEscape(action)), body, caller, &out)
	return out, err
}

// DisconnectHarness forgets kind's connection credentials (tasks stay).
func (c *Client) DisconnectHarness(ctx context.Context, kind string) (HarnessStatus, error) {
	var out HarnessStatus
	err := c.do(ctx, "DELETE", c.harnessPath(kind, "/connection"), nil, &out)
	return out, err
}
