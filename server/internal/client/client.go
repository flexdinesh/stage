// Package client is a typed client for the stage REST API (docs/api.md).
// The CLI, the stdio MCP server and the in-server HTTP MCP endpoint all go
// through it, so the server stays the only writer and validator.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/filelock"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// DefaultURL is the server address when STAGE_URL is unset.
const DefaultURL = "http://127.0.0.1:7380"

// socketBase is the request URL base for unix socket and in-process clients
// (Host "stage").
const socketBase = "http://stage"

// Resolution is the server URL a client uses and where it came from.
type Resolution struct {
	URL string
	// Source: "--url", "STAGE_URL", "default socket" or "default".
	Source string
}

// Resolve picks the server URL: flagURL (--url), else STAGE_URL, else the
// private default socket of the data dir getenv selects (STAGE_DATA_DIR or
// the installation's default) when a live server owns it (its lock is
// held), else DefaultURL. A stale socket file left by a crashed server is
// skipped, not dialed.
func Resolve(flagURL string, getenv func(string) string) Resolution {
	if flagURL != "" {
		return Resolution{URL: flagURL, Source: "--url"}
	}
	if v := getenv("STAGE_URL"); v != "" {
		return Resolution{URL: v, Source: "STAGE_URL"}
	}
	if sock, ok := liveDefaultSocket(getenv); ok {
		return Resolution{URL: "unix://" + sock, Source: "default socket"}
	}
	return Resolution{URL: DefaultURL, Source: "default"}
}

const AgentURLEnv = "STAGE_AGENT_URL"

// ResolveAgent keeps explicit destinations intact and prefers the private
// local agent socket when the caller has not selected an address.
func ResolveAgent(flagURL string, getenv func(string) string) Resolution {
	if flagURL == "" {
		if v := getenv(AgentURLEnv); v != "" {
			return Resolution{URL: v, Source: AgentURLEnv}
		}
		if getenv("STAGE_URL") == "" {
			if r, ok := LocalAgent(getenv); ok {
				return r
			}
		}
	}
	return Resolve(flagURL, getenv)
}

func LocalAgent(getenv func(string) string) (Resolution, bool) {
	dir, err := config.DataDirFrom(getenv)
	if err != nil {
		return Resolution{}, false
	}
	path, err := config.AgentSocket(getenv, dir)
	if err != nil || !heldSocket(path) {
		return Resolution{}, false
	}
	return Resolution{URL: "unix://" + path, Source: "private agent socket"}, true
}

func liveDefaultSocket(getenv func(string) string) (string, bool) {
	dir, err := config.DataDirFrom(getenv)
	if err != nil {
		return "", false
	}
	sock, err := config.DefaultSocket(getenv, dir)
	if err != nil {
		return "", false
	}
	return sock, heldSocket(sock)
}

func heldSocket(path string) bool {
	held, err := filelock.Held(listen.LockPath(path))
	return err == nil && held
}

// VersionError: the server speaks another API version than this client.
type VersionError struct {
	BaseURL string
	Server  string // the server's Stage-Api-Version
}

func (e *VersionError) Error() string {
	return fmt.Sprintf("stage server at %s speaks API v%s, this client v%d: install the CLI and server from the same release", e.BaseURL, e.Server, buildinfo.APIVersion)
}

// Client calls the REST API at BaseURL.
type Client struct {
	// BaseURL is the server address as configured (reported to agents and
	// in errors): http(s)://host:port or unix:///abs/path.sock.
	BaseURL string
	HTTP    *http.Client
	// base prefixes request paths (BaseURL, or socketBase).
	base string
	// err is an invalid BaseURL, returned by every request.
	err           error
	toolTransport bool
	credential    func() (Credential, error)
	// team is the Teams v1 selection sent as TeamHeader (zero: none).
	team int64
	// harnessRoot replaces /api/harnesses for harness setup ("": that).
	harnessRoot string
}

// New returns a client for baseURL (DefaultURL when empty): http(s)://host:port,
// or unix:///abs/path.sock (same syntax as STAGE_LISTEN) to dial a unix
// socket. An invalid socket address makes every request fail with its error.
func New(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	c := &Client{BaseURL: baseURL, base: baseURL, HTTP: &http.Client{Timeout: 2 * time.Minute}}
	if strings.HasPrefix(baseURL, "unix:") {
		a, err := listen.Parse(baseURL)
		if err != nil {
			c.err = fmt.Errorf("stage URL: %w", err)
			return c
		}
		path := a.Address
		c.base = socketBase
		c.HTTP.Transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", path)
			},
		}
	}
	return c
}

// NewInProcess returns a client whose requests h serves directly, with no
// network: the server's own HTTP MCP endpoint uses it with the /api router.
// baseURL is only reported (BaseURL).
func NewInProcess(h http.Handler, baseURL string) *Client {
	return &Client{
		BaseURL: baseURL, base: socketBase,
		HTTP: &http.Client{Timeout: 2 * time.Minute, Transport: HandlerTransport(h)},
	}
}

// HandlerTransport is an http.RoundTripper that serves each request with h
// in the calling goroutine and returns the buffered response.
func HandlerTransport(h http.Handler) http.RoundTripper { return handlerTransport{h} }

type handlerTransport struct{ h http.Handler }

func (t handlerTransport) RoundTrip(req *http.Request) (res *http.Response, err error) {
	r := req.Clone(req.Context())
	if r.Body == nil {
		r.Body = http.NoBody
	}
	defer r.Body.Close()
	r.RequestURI = r.URL.RequestURI()
	if r.Host == "" {
		r.Host = r.URL.Host
	}
	rec := httptest.NewRecorder()
	defer func() {
		if p := recover(); p != nil {
			res, err = nil, fmt.Errorf("in-process %s %s: panic: %v", r.Method, r.URL.Path, p)
		}
	}()
	t.h.ServeHTTP(rec, r)
	return rec.Result(), nil
}

// Error is a non-2xx API response. A stale confirmation can carry a fresh preview.
type Error struct {
	Status  int
	Msg     string
	Code    string
	Preview json.RawMessage
}

func (e *Error) Error() string { return fmt.Sprintf("stage API %d: %s", e.Status, e.Msg) }

// IsStatus reports whether err is an API error with that status.
func IsStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

// Task is the API Task shape.
type Task struct {
	// Links are from the session's latest stored observation.
	Links execution.Links `json:"links"`
	contract.Task
	// StageLink opens the task in Stage; empty in lists.
	StageLink string `json:"stageLink,omitempty"`
	// Result: the newest published result (Teams v1, #901); omitted when
	// none.
	Result *contract.PublishedResult `json:"result,omitempty"`
	// Work: recorded work details (ADR 0039); omitted when none and in lists.
	Work *contract.WorkDetails `json:"work,omitempty"`
	// Stop: only in PauseTask's and StopTask's answers, when Stage persisted the stop.
	Stop *TaskStop `json:"stop,omitempty"`
}

// TaskStop is a persisted stop's state (docs/api/shared-work.md "Machine
// runs"). "pending": not confirmed yet, the machine may be offline; Stage
// sends it again.
type TaskStop struct {
	State string `json:"state"`
}

// Acceptance is an accepted result with its shared result (Teams v1, #901).
type Acceptance struct {
	contract.Acceptance
	Result *contract.PublishedResult `json:"result,omitempty"`
}

// TaskDetail is GET /api/tasks/:id.
type TaskDetail struct {
	FinalReply  *execution.Reply `json:"finalReply,omitempty"`
	Usage       *execution.Usage `json:"usage,omitempty"` // the current session's, when its harness reports one
	Facts       []execution.Fact `json:"facts,omitempty"`
	Sessions    []TaskSession    `json:"sessions"`
	Acceptances []Acceptance     `json:"acceptances"`
	Task
	Events []contract.TaskEvent `json:"events"`
	Tree   *TreeDetail          `json:"tree"` // the task's tree (null outside one)
	// CurrentHandoffs: what the current launch attempt appended, one per need.
	CurrentHandoffs []contract.Handoff `json:"currentHandoffs"`
	// AgentInbox: the agent's questions and the user's messages under its
	// claim (null when not agent-run).
	AgentInbox *contract.AgentInbox `json:"agentInbox"`
	// Brief: the pickup brief, only from TaskWithBrief.
	Brief string `json:"brief,omitempty"`
}

// TaskSession summarizes a recorded attempt for task detail.
type TaskSession struct {
	Attempt     int                 `json:"attempt"`
	Session     contract.SessionRef `json:"session"`
	Current     bool                `json:"current"`
	RecordedAt  time.Time           `json:"recordedAt"`
	Title       string              `json:"title,omitempty"`
	State       string              `json:"state"`
	StateReason string              `json:"stateReason"`
	ObservedAt  *time.Time          `json:"observedAt"`
	Links       *execution.Links    `json:"links,omitempty"`
	CreatedAt   *time.Time          `json:"createdAt,omitempty"`
	ActiveAt    *time.Time          `json:"activeAt,omitempty"`
}

// TreeDetail is a tree with its members, edges and levels.
type TreeDetail struct {
	contract.Tree
	// StageLink opens the tree in Stage.
	StageLink string              `json:"stageLink,omitempty"`
	Tasks     []Task              `json:"tasks"`
	Edges     []contract.TreeEdge `json:"edges"`
	Levels    [][]int64           `json:"levels"`
}

// ScheduleRun is one fire of a schedule (detail reads include the task).
type ScheduleRun struct {
	contract.Attribution
	ID         int64     `json:"id"`
	ScheduleID int64     `json:"scheduleId"`
	FireAt     time.Time `json:"fireAt"`
	Outcome    string    `json:"outcome"`
	TaskID     *int64    `json:"taskId"`
	Detail     string    `json:"detail"`
	At         time.Time `json:"at"`
	Task       *Task     `json:"task"`
}

// AsToolTransport identifies requests from the local stdio MCP server.
func (c *Client) AsToolTransport() *Client {
	tool := *c
	tool.toolTransport = true
	return &tool
}

// ScheduleDetail is GET /api/schedules/:id.
type ScheduleDetail struct {
	contract.Schedule
	Runs []ScheduleRun `json:"runs"`
}

// CreateTask is the POST /api/tasks body (nil = omitted).
type CreateTask struct {
	ConnectionID    int64                `json:"connectionId,omitempty"`
	WorkspaceID     string               `json:"workspaceId,omitempty"`
	OriginSession   *contract.SessionRef `json:"originSession,omitempty"`
	ExecutionConfig *execution.Config    `json:"executionConfig,omitempty"`
	ProjectID       int64                `json:"projectId,omitempty"`
	Title           string               `json:"title"`
	Prompt          string               `json:"prompt"`
	InitialNote     *string              `json:"initialNote,omitempty"`
	TreeID          *int64               `json:"treeId,omitempty"`
	Needs           []int64              `json:"needs,omitempty"`
	RunBy           *contract.RunBy      `json:"runBy,omitempty"`
	Review          *contract.Review     `json:"review,omitempty"`
	AttachmentIDs   []int64              `json:"attachmentIds,omitempty"`
	// Claim: create and claim it for the caller (CreateClaimedTask).
	Claim bool `json:"claim,omitempty"`
	// Exclusive (with Claim; nil = true): the claim holds the task for the
	// caller's session (ADR 0025).
	Exclusive *bool `json:"exclusive,omitempty"`
	// Reporter (with Claim): who the claimant says it is.
	Reporter *contract.Reporter `json:"reporter,omitempty"`
	Start    bool               `json:"start,omitempty"`
	// AutoMachine: Stage picks the machine when it starts (ADR 0040).
	AutoMachine bool `json:"autoMachine,omitempty"`
}

// CreateSchedule is the POST /api/schedules body.
type CreateSchedule struct {
	ConnectionID    int64                `json:"connectionId,omitempty"`
	WorkspaceID     string               `json:"workspaceId,omitempty"`
	OriginSession   *contract.SessionRef `json:"originSession,omitempty"`
	ExecutionConfig *execution.Config    `json:"executionConfig,omitempty"`
	ProjectID       int64                `json:"projectId,omitempty"`
	Title           string               `json:"title"`
	Prompt          string               `json:"prompt"`
	Notes           *string              `json:"notes,omitempty"`
	AttachmentIDs   []int64              `json:"attachmentIds,omitempty"`
	Cron            string               `json:"cron"`
	Tz              string               `json:"tz"`
	Paused          bool                 `json:"paused,omitempty"`
	RunBy           *contract.RunBy      `json:"runBy,omitempty"`
}

// Patch is a partial update body: absent keys are unchanged, nil values
// clear nullable fields (PATCH semantics in docs/api.md).
type Patch map[string]any

// Followup is the POST /api/tasks/:id/followup body.
type TaskQuery struct {
	OriginSession *contract.SessionRef
	ProjectID     *int64
	ScheduleID    *int64
	States        []string
	Q             string
	From, To      *time.Time // createdAt
	CompletedFrom *time.Time
	// Finished: "false" (work left, not archived), "true" (completed or
	// closed) or "all". "": true with CompletedFrom, else false.
	Finished string
	// Readiness: ready | blocked.
	Readiness string
}

// do sends a request and decodes a 2xx response into out.
func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	_, err := c.doStatus(ctx, method, path, body, out)
	return err
}

// doStatus is do returning the 2xx status code.
func (c *Client) doStatus(ctx context.Context, method, path string, body any, out any) (int, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.send(req, out)
}

func (c *Client) send(req *http.Request, out any) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	if c.toolTransport {
		req.Header.Set(principal.ToolTransportHeader, "mcp")
	}
	res, err := c.roundTrip(req)
	if err != nil {
		if c.credential != nil {
			return 0, fmt.Errorf("Stage request to %s: %w", c.BaseURL, err)
		}
		return 0, fmt.Errorf("stage unreachable at %s (set STAGE_URL, or start the local service: `stage service start`): %w", c.BaseURL, err)
	}
	return c.readResponse(res, out)
}

func (c *Client) readResponse(res *http.Response, out any) (int, error) {
	defer res.Body.Close()
	if err := c.checkVersion(res); err != nil {
		return 0, err
	}
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, err
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return 0, &Error{Status: res.StatusCode, Msg: "Stage redirected the request. Select the exact Stage address."}
	}
	if res.StatusCode >= 400 {
		var eb struct {
			Error   string          `json:"error"`
			Code    string          `json:"code"`
			Preview json.RawMessage `json:"preview"`
		}
		if json.Unmarshal(data, &eb) != nil || eb.Error == "" {
			eb.Error = strings.TrimSpace(string(data))
		}
		return 0, &Error{Status: res.StatusCode, Msg: eb.Error, Code: eb.Code, Preview: eb.Preview}
	}
	if out == nil || len(data) == 0 {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.Unmarshal(data, out)
}

// checkVersion refuses a response from a server on another API version.
// A response without the header (a server predating it) is accepted.
func (c *Client) checkVersion(res *http.Response) error {
	if v := res.Header.Get(buildinfo.APIVersionHeader); v != "" && v != strconv.Itoa(buildinfo.APIVersion) {
		return &VersionError{BaseURL: c.BaseURL, Server: v}
	}
	return nil
}

// Health is GET /api/health (docs/api.md).
type Health struct {
	Status       string     `json:"status"`
	DB           string     `json:"db"`
	Service      string     `json:"service"`
	Identity     string     `json:"identity"`
	Version      string     `json:"version"`
	Commit       string     `json:"commit"`
	APIVersion   int        `json:"apiVersion"`
	InstanceID   string     `json:"instanceId"`
	StartedAt    *time.Time `json:"startedAt"`
	Schema       int64      `json:"schema"`
	Engine       string     `json:"engine"` // sqlite | postgres
	SharedAccess bool       `json:"sharedAccess,omitempty"`
	SetupPending bool       `json:"setupPending,omitempty"`
	// Harnesses is each connected harness's last known state.
	Harnesses []struct {
		Kind         string  `json:"kind"`
		ConnectionID int64   `json:"connectionId"`
		Configured   bool    `json:"configured"`
		Connected    bool    `json:"connected"`
		LastError    *string `json:"lastError"`
	} `json:"harnesses"`
}

// Health fetches GET /api/health. A 503 (database down) still returns the
// decoded body, with the *Error. A response that is not a Stage server's
// health is an error. It does not apply the API version check, so callers
// can report a mismatch.
func (c *Client) Health(ctx context.Context) (Health, error) {
	var h Health
	if c.err != nil {
		return h, c.err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.base+"/api/health", nil)
	if err != nil {
		return h, err
	}
	res, err := c.roundTrip(req)
	if err != nil {
		return h, fmt.Errorf("stage unreachable at %s: %w", c.BaseURL, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return h, err
	}
	if json.Unmarshal(data, &h) != nil || (h.Service != buildinfo.Service && h.Status == "") {
		return h, fmt.Errorf("%s did not answer as a stage server (HTTP %d)", c.BaseURL, res.StatusCode)
	}
	if res.StatusCode != http.StatusOK {
		return h, &Error{Status: res.StatusCode, Msg: "database " + h.DB}
	}
	return h, nil
}

// AccessStatus discovers capabilities without credentials. The installation
// ID is useful only together with the client's exact configured target.
type AccessStatus struct {
	Mode           string `json:"mode"`
	InstallationID string `json:"installationId"`
	AgentOnly      bool   `json:"agentOnly"`
	// AgentCredentials: this agent socket admits a team-bound agent
	// credential (shared servers, #902).
	AgentCredentials bool `json:"agentCredentials,omitempty"`
}

func (c *Client) AccessStatus(ctx context.Context) (AccessStatus, error) {
	var status AccessStatus
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/auth/status", nil)
	if err != nil {
		return status, err
	}
	if c.err != nil {
		return status, c.err
	}
	h := *c.HTTP
	h.CheckRedirect = rejectRedirect
	res, err := h.Do(req)
	if err != nil {
		return status, err
	}
	_, err = c.readResponse(res, &status)
	return status, err
}

func setID(q url.Values, key string, id *int64) {
	if id != nil {
		q.Set(key, strconv.FormatInt(*id, 10))
	}
}

func withQuery(path string, q url.Values) string {
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// Projects lists active projects.
func (c *Client) Projects(ctx context.Context) ([]contract.Project, error) {
	out, err := c.ListProjects(ctx)
	return out.Projects, err
}

// Tasks lists tasks (updatedAt desc).
func (c *Client) Tasks(ctx context.Context, f TaskQuery) ([]Task, error) {
	q := url.Values{}
	if f.OriginSession != nil {
		q.Set("originConnectionId", strconv.FormatInt(f.OriginSession.ConnectionID, 10))
		q.Set("originSessionId", f.OriginSession.ExternalSessionID)
	}
	setID(q, "project", f.ProjectID)
	setID(q, "schedule", f.ScheduleID)
	if len(f.States) > 0 {
		q.Set("state", strings.Join(f.States, ","))
	}
	if f.Q != "" {
		q.Set("q", f.Q)
	}
	for key, t := range map[string]*time.Time{"from": f.From, "to": f.To, "completedFrom": f.CompletedFrom} {
		if t != nil {
			q.Set(key, t.UTC().Format(time.RFC3339Nano))
		}
	}
	if f.Finished != "" {
		q.Set("finished", f.Finished)
	}
	if f.Readiness != "" {
		q.Set("readiness", f.Readiness)
	}
	var out struct {
		Tasks []Task `json:"tasks"`
	}
	err := c.do(ctx, http.MethodGet, withQuery("/api/tasks", q), nil, &out)
	return out.Tasks, err
}

func taskPath(id int64, action string) string {
	p := "/api/tasks/" + strconv.FormatInt(id, 10)
	if action != "" {
		p += "/" + action
	}
	return p
}

// Task reads one task with events, session and tree.
func (c *Client) Task(ctx context.Context, id int64) (TaskDetail, error) {
	var out TaskDetail
	err := c.do(ctx, http.MethodGet, taskPath(id, ""), nil, &out)
	return out, err
}

// TaskWithBrief is GET /api/tasks/:id?brief=1: the task and its pickup
// brief (what an agent needs to pick it up from its current state).
func (c *Client) TaskWithBrief(ctx context.Context, id int64) (TaskDetail, error) {
	var out TaskDetail
	err := c.do(ctx, http.MethodGet, taskPath(id, "")+"?brief=1", nil, &out)
	return out, err
}

// CreateTask creates a task (backlog, or launching when Start).
func (c *Client) CreateTask(ctx context.Context, in CreateTask) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, "/api/tasks", in, &out)
	return out, err
}

// CreateClaimedTask creates a task and claims it for caller (ADR 0022):
// the claim response with the brief.
func (c *Client) CreateClaimedTask(ctx context.Context, in CreateTask, caller *contract.SessionRef) (TaskClaim, error) {
	in.Claim = true
	var out TaskClaim
	err := c.doCaller(ctx, http.MethodPost, "/api/tasks", in, caller, &out)
	return out, err
}

// UpdateTask patches a task.
func (c *Client) UpdateTask(ctx context.Context, id int64, p Patch) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPatch, taskPath(id, ""), p, &out)
	return out, err
}

// DeleteTask deletes an unstarted task (409 once started: archive it).
func (c *Client) DeleteTask(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, taskPath(id, ""), nil, nil)
}

// ArchiveTask archives (archived) or unarchives a task.
func (c *Client) ArchiveTask(ctx context.Context, id int64, archived bool) (Task, error) {
	action := "unarchive"
	if archived {
		action = "archive"
	}
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, action), nil, &out)
	return out, err
}

// StartTask launches a task on its connection.
func (c *Client) StartTask(ctx context.Context, id int64) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, "start"), nil, &out)
	return out, err
}

// StopTask interrupts a task's session. Task.Stop is pending when its machine
// is out of reach: Stage sends the stop once it is back.
func (c *Client) StopTask(ctx context.Context, id int64) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, "stop"), nil, &out)
	return out, err
}

// PauseTask pauses a task's run: after the agent's current turn (PauseTurn) or
// now. Task.Stop as in StopTask.
func (c *Client) PauseTask(ctx context.Context, id int64, when contract.PauseWhen) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, "pause"), map[string]contract.PauseWhen{"when": when}, &out)
	return out, err
}

// ResumeTask withdraws a requested pause, or continues a paused session.
func (c *Client) ResumeTask(ctx context.Context, id int64) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, "resume"), nil, &out)
	return out, err
}

// DuplicateTask creates a new backlog task from an existing task.
func (c *Client) DuplicateTask(ctx context.Context, id int64) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, taskPath(id, "duplicate"), nil, &out)
	return out, err
}

// SetNeeds replaces a task's needs (PUT /api/tasks/:id/needs); empty clears
// them.
func (c *Client) SetNeeds(ctx context.Context, id int64, needs []int64) (Task, error) {
	if needs == nil {
		needs = []int64{}
	}
	var out Task
	err := c.do(ctx, http.MethodPut, taskPath(id, "needs"), map[string][]int64{"needs": needs}, &out)
	return out, err
}

// TreeQuery filters GET /api/trees: Status active (default; plus open
// trees completed since CompletedFrom) | done | archived | all; All is
// Status all.
type TreeQuery struct {
	All           bool
	Status        string
	ProjectID     *int64
	CompletedFrom *time.Time
}

// NewTree is the POST /api/trees body.
type NewTree struct {
	Title  string                `json:"title"`
	RunBy  *contract.RunBy       `json:"runBy,omitempty"`
	Review *contract.Review      `json:"review,omitempty"`
	Tasks  []contract.TreeMember `json:"tasks"`
}

// TreeStart is POST /api/trees/:id/start: the members started (launching;
// the server sends them after it answers) and the ones that failed to start.
type TreeStart struct {
	Started []Task            `json:"started"`
	Errors  []TreeMemberError `json:"errors"`
}

// TreeMemberError is a member a tree action failed on.
type TreeMemberError struct {
	TaskID int64  `json:"taskId"`
	Error  string `json:"error"`
	Code   string `json:"code,omitempty"`
}

// TreePause is a tree pause's or resume's answer: the tree, the running
// members it paused or resumed, and the ones that failed.
type TreePause struct {
	Tree   contract.Tree     `json:"tree"`
	Tasks  []Task            `json:"tasks"`
	Errors []TreeMemberError `json:"errors"`
}

func treePath(id int64, action string) string {
	p := "/api/trees/" + strconv.FormatInt(id, 10)
	if action != "" {
		p += "/" + action
	}
	return p
}

// Trees lists trees with their member roll-up.
func (c *Client) Trees(ctx context.Context, f TreeQuery) ([]contract.TreeSummary, error) {
	q := url.Values{}
	if f.All {
		q.Set("all", "1")
	}
	if f.Status != "" {
		q.Set("status", f.Status)
	}
	setID(q, "project", f.ProjectID)
	if f.CompletedFrom != nil {
		q.Set("completedFrom", f.CompletedFrom.UTC().Format(time.RFC3339))
	}
	var out struct {
		Trees []contract.TreeSummary `json:"trees"`
	}
	err := c.do(ctx, http.MethodGet, withQuery("/api/trees", q), nil, &out)
	return out.Trees, err
}

// Tree reads one tree with its members, edges and levels.
func (c *Client) Tree(ctx context.Context, id int64) (TreeDetail, error) {
	var out TreeDetail
	err := c.do(ctx, http.MethodGet, treePath(id, ""), nil, &out)
	return out, err
}

// CreateTree creates a tree from existing tasks.
func (c *Client) CreateTree(ctx context.Context, in NewTree) (TreeDetail, error) {
	if in.Tasks == nil {
		in.Tasks = []contract.TreeMember{}
	}
	var out TreeDetail
	err := c.do(ctx, http.MethodPost, "/api/trees", in, &out)
	return out, err
}

// UpdateTree patches a tree (title, runBy, status).
func (c *Client) UpdateTree(ctx context.Context, id int64, p Patch) (TreeDetail, error) {
	var out TreeDetail
	err := c.do(ctx, http.MethodPatch, treePath(id, ""), p, &out)
	return out, err
}

// CloseTask closes a task (ADR 0031); held: review required kept an
// agent's close for a person.
func (c *Client) CloseTask(ctx context.Context, id int64, in contract.CloseRequest) (TaskClose, error) {
	var out TaskClose
	err := c.do(ctx, http.MethodPost, taskPath(id, "close"), in, &out)
	return out, err
}

// TaskClose is POST /api/tasks/:id/close.
type TaskClose struct {
	Task Task `json:"task"`
	Held bool `json:"held"`
}

// FinishTree completes (status completed) or closes a tree; members neither
// completed nor closed are closed with it.
func (c *Client) FinishTree(ctx context.Context, id int64, status contract.TreeStatus, in contract.FinishRequest) (TreeDetail, error) {
	action := "close"
	if status == contract.TreeCompleted {
		action = "complete"
	}
	var out TreeDetail
	err := c.do(ctx, http.MethodPost, treePath(id, action), in, &out)
	return out, err
}

// ReopenTree reopens a finished tree and the members closed with it.
func (c *Client) ReopenTree(ctx context.Context, id int64) (TreeDetail, error) {
	var out TreeDetail
	err := c.do(ctx, http.MethodPost, treePath(id, "reopen"), struct{}{}, &out)
	return out, err
}

// ArchiveTree sets (or, archived false, clears) a tree's archive flag.
func (c *Client) ArchiveTree(ctx context.Context, id int64, archived bool) (TreeDetail, error) {
	action := "unarchive"
	if archived {
		action = "archive"
	}
	var out TreeDetail
	err := c.do(ctx, http.MethodPost, treePath(id, action), struct{}{}, &out)
	return out, err
}

// DeleteTree deletes an unstarted tree and its tasks (409 once a member
// started: archive it).
func (c *Client) DeleteTree(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, treePath(id, ""), nil, nil)
}

// DissolveTree removes a tree; its tasks stay, their needs go.
func (c *Client) DissolveTree(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodPost, treePath(id, "dissolve"), nil, nil)
}

// AddToTree adds task taskID to tree id; needs nil keeps the task's needs.
func (c *Client) AddToTree(ctx context.Context, id, taskID int64, needs *[]int64) (TreeDetail, error) {
	body := struct {
		TaskID int64    `json:"taskId"`
		Needs  *[]int64 `json:"needs,omitempty"`
	}{taskID, needs}
	var out TreeDetail
	err := c.do(ctx, http.MethodPost, treePath(id, "tasks"), body, &out)
	return out, err
}

// RemoveFromTree splices task taskID out of tree id (its dependents take
// its needs).
func (c *Client) RemoveFromTree(ctx context.Context, id, taskID int64) error {
	return c.do(ctx, http.MethodDelete, treePath(id, "tasks/"+strconv.FormatInt(taskID, 10)), nil, nil)
}

// StartTree starts every ready member of tree id.
func (c *Client) StartTree(ctx context.Context, id int64) (TreeStart, error) {
	var out TreeStart
	err := c.do(ctx, http.MethodPost, treePath(id, "start"), nil, &out)
	return out, err
}

// PauseTree starts nothing new of tree id; now also pauses its running
// members, otherwise they finish.
func (c *Client) PauseTree(ctx context.Context, id int64, now bool) (TreePause, error) {
	running := "finish"
	if now {
		running = "now"
	}
	var out TreePause
	err := c.do(ctx, http.MethodPost, treePath(id, "pause"), map[string]string{"running": running}, &out)
	return out, err
}

// ResumeTree resumes tree id and the members its pause stopped.
func (c *Client) ResumeTree(ctx context.Context, id int64) (TreePause, error) {
	var out TreePause
	err := c.do(ctx, http.MethodPost, treePath(id, "resume"), nil, &out)
	return out, err
}

// TreeTargetRequest is POST /api/trees/:id/target: the run target
// dimensions to change on every backlog member (nil: keep; model and effort
// "": the harness default).
type TreeTargetRequest struct {
	MachineID   *int64  `json:"machineId,omitempty"`
	AutoMachine *bool   `json:"autoMachine,omitempty"`
	Harness     *string `json:"harness,omitempty"`
	Model       *string `json:"model,omitempty"`
	Effort      *string `json:"effort,omitempty"`
}

// TreeTargetDraft is the partial target a skipped member would have had.
type TreeTargetDraft struct {
	MachineID    *int64  `json:"machineId"`
	Harness      *string `json:"harness"`
	ConnectionID *int64  `json:"connectionId"`
	WorkspaceID  *string `json:"workspaceId"`
	Model        string  `json:"model"`
	Effort       string  `json:"effort"`
}

// TreeTargetSkip is a member the change could not apply to: field
// (machine | harness | workspace | model | effort | state) needs a choice.
type TreeTargetSkip struct {
	TaskID int64           `json:"taskId"`
	Field  string          `json:"field"`
	Reason string          `json:"reason"`
	Draft  TreeTargetDraft `json:"draft"`
}

// TreeTarget is POST /api/trees/:id/target's result.
type TreeTarget struct {
	Updated   []int64          `json:"updated"`
	Unchanged []int64          `json:"unchanged"`
	Skipped   []TreeTargetSkip `json:"skipped"`
}

// SetTreeTarget changes one run target dimension on every backlog member.
func (c *Client) SetTreeTarget(ctx context.Context, id int64, in TreeTargetRequest) (TreeTarget, error) {
	var out TreeTarget
	err := c.do(ctx, http.MethodPost, treePath(id, "target"), in, &out)
	return out, err
}

func sessionPath(ref contract.SessionRef) string {
	return "/api/connections/" + strconv.FormatInt(ref.ConnectionID, 10) + "/sessions/" + url.PathEscape(ref.ExternalSessionID)
}
func schedulePath(id int64, action string) string {
	p := "/api/schedules/" + strconv.FormatInt(id, 10)
	if action != "" {
		p += "/" + action
	}
	return p
}

// Schedules lists schedules (next fire first); dueWithin (a Go duration,
// "" = any) keeps unpaused schedules firing within it.
func (c *Client) Schedules(ctx context.Context, projectID *int64, dueWithin string) ([]contract.Schedule, error) {
	q := url.Values{}
	setID(q, "project", projectID)
	if dueWithin != "" {
		q.Set("dueWithin", dueWithin)
	}
	var out struct {
		Schedules []contract.Schedule `json:"schedules"`
	}
	err := c.do(ctx, http.MethodGet, withQuery("/api/schedules", q), nil, &out)
	return out.Schedules, err
}

// Schedule reads one schedule with its recent runs.
func (c *Client) Schedule(ctx context.Context, id int64) (ScheduleDetail, error) {
	var out ScheduleDetail
	err := c.do(ctx, http.MethodGet, schedulePath(id, ""), nil, &out)
	return out, err
}

// CreateSchedule creates a recurring schedule.
func (c *Client) CreateSchedule(ctx context.Context, in CreateSchedule) (contract.Schedule, error) {
	var out contract.Schedule
	err := c.do(ctx, http.MethodPost, "/api/schedules", in, &out)
	return out, err
}

// UpdateSchedule patches a schedule (incl. paused).
func (c *Client) UpdateSchedule(ctx context.Context, id int64, p Patch) (contract.Schedule, error) {
	var out contract.Schedule
	err := c.do(ctx, http.MethodPatch, schedulePath(id, ""), p, &out)
	return out, err
}

// DeleteSchedule deletes a schedule (spawned tasks stay).
func (c *Client) DeleteSchedule(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, schedulePath(id, ""), nil, nil)
}

// RunSchedule spawns and starts a task now.
func (c *Client) RunSchedule(ctx context.Context, id int64) (Task, error) {
	var out Task
	err := c.do(ctx, http.MethodPost, schedulePath(id, "run"), nil, &out)
	return out, err
}

// PreviewSchedule returns the next three fires of cron in tz.
func (c *Client) PreviewSchedule(ctx context.Context, cron, tz string) ([]time.Time, error) {
	var out struct {
		Next []time.Time `json:"next"`
	}
	err := c.do(ctx, http.MethodPost, "/api/schedules/preview", map[string]string{"cron": cron, "tz": tz}, &out)
	return out.Next, err
}

type SessionContext struct {
	Session contract.SessionRef `json:"session"`
	Task    *Task               `json:"task"`
	Project *contract.Project   `json:"project"`
	Links   execution.Links     `json:"links"`
	Title   string              `json:"title"`
}

func (c *Client) SessionContext(ctx context.Context, ref contract.SessionRef) (SessionContext, error) {
	var out SessionContext
	err := c.do(ctx, http.MethodGet, sessionPath(ref)+"/context", nil, &out)
	return out, err
}
func (c *Client) Connections(ctx context.Context) ([]contract.HarnessConnection, error) {
	var out struct {
		Connections []contract.HarnessConnection `json:"connections"`
	}
	err := c.do(ctx, http.MethodGet, "/api/connections", nil, &out)
	return out.Connections, err
}

// ResolveConnection is GET /api/connections/resolve: the active configured
// connection of harness kind on this caller's machine (through a worker's
// agent gateway, that machine; else the server's). With a session, 404 also
// when that harness says it has no such session.
func (c *Client) ResolveConnection(ctx context.Context, kind, session string) (contract.HarnessConnection, error) {
	path := "/api/connections/resolve?harness=" + url.QueryEscape(kind)
	if session != "" {
		path += "&session=" + url.QueryEscape(session)
	}
	var out contract.HarnessConnection
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// SetAutoComplete is PUT /api/connections/{id}/auto-complete.
func (c *Client) SetAutoComplete(ctx context.Context, id int64, on bool) (contract.HarnessConnection, error) {
	var out struct {
		Connection contract.HarnessConnection `json:"connection"`
	}
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/connections/%d/auto-complete", id), map[string]bool{"autoComplete": on}, &out)
	return out.Connection, err
}
func (c *Client) Capabilities(ctx context.Context, id int64) (execution.Capabilities, error) {
	return c.capabilities(ctx, id, nil)
}

// DestinationCapabilities reads features for an exact connection workspace.
func (c *Client) DestinationCapabilities(ctx context.Context, id int64, workspaceID string) (execution.Capabilities, error) {
	return c.capabilities(ctx, id, url.Values{"workspaceId": {workspaceID}})
}

func (c *Client) capabilities(ctx context.Context, id int64, q url.Values) (execution.Capabilities, error) {
	var out execution.Capabilities
	path := withQuery(fmt.Sprintf("/api/connections/%d/capabilities", id), q)
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// Ref is GET /api/refs/resolve: what a pasted reference names.
type Ref struct {
	Links        execution.Links      `json:"links"`
	SessionTitle string               `json:"sessionTitle,omitempty"`
	Session      *contract.SessionRef `json:"session"`
	Kind         string               `json:"kind"` // task | tree | schedule | project | journal | session
	TaskID       *int64               `json:"taskId"`
	Attempt      *int                 `json:"attempt,omitempty"`
	TreeID       *int64               `json:"treeId,omitempty"`
	ScheduleID   *int64               `json:"scheduleId,omitempty"`
	GoalID       *int64               `json:"goalId,omitempty"`
	ProjectID    *int64               `json:"projectId,omitempty"`
	EntryID      *int64               `json:"entryId,omitempty"`
}

// ResolveRef reads a stage task, tree, schedule, project, journal entry or
// session link, a harness session link, #task id or session id.
func (c *Client) ResolveRef(ctx context.Context, ref string) (Ref, error) {
	var out Ref
	err := c.do(ctx, http.MethodGet, withQuery("/api/refs/resolve", url.Values{"ref": {ref}}), nil, &out)
	return out, err
}

// Upload stores an image attachment.
func (c *Client) Upload(ctx context.Context, name string, data []byte) (contract.Attachment, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return contract.Attachment{}, err
	}
	if _, err := fw.Write(data); err != nil {
		return contract.Attachment{}, err
	}
	if err := mw.Close(); err != nil {
		return contract.Attachment{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/uploads", &buf)
	if err != nil {
		return contract.Attachment{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var out contract.Attachment
	_, err = c.send(req, &out)
	return out, err
}

// Preferences is GET /api/preferences.
type Preferences struct {
	DefaultConnectionID *int64 `json:"defaultConnectionId"`
	// NotifyEvents is empty for agents on a shared server.
	NotifyEvents []contract.NotificationEvent `json:"notifyEvents"`
}

// Preferences reads the default connection for new tasks and notify events.
func (c *Client) Preferences(ctx context.Context) (Preferences, error) {
	var out Preferences
	err := c.do(ctx, http.MethodGet, "/api/preferences", nil, &out)
	return out, err
}
