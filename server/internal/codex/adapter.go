package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

// Adapter is one Codex connection: the daemon a Client reaches, for the
// connection Stage recorded for its Codex home.
type Adapter struct {
	client     *Client
	connection int64
	// command is the CLI the resume command names ("codex" by default).
	command string
	now     func() time.Time

	mu        sync.Mutex
	health    execution.Health
	healthAt  time.Time
	models    []model
	modelsAt  time.Time
	modelsErr error
	approvals *approvalWatch
	// settings are the last permissions read for each thread: Codex reports
	// them only while a client is attached.
	settings map[string]threadSettings
	// usage is the last token usage Codex pushed for each thread.
	usage map[string]execution.Usage
	sends [32]sync.Mutex // serialize Stage follow-ups to the same thread
}

// Cache windows: health is read on every sync tick; the model catalog
// changes with Codex releases.
const (
	healthTTL = 5 * time.Second
	modelsTTL = time.Minute
)

// New adapts client for connection. command is the configured CLI ("" =
// codex), named by resume commands.
func New(client *Client, connection int64, command string) *Adapter {
	if strings.TrimSpace(command) == "" {
		command = "codex"
	}
	return &Adapter{client: client, connection: connection, command: command, now: time.Now}
}

var _ execution.Adapter = (*Adapter)(nil)
var _ execution.LinkResolver = (*Adapter)(nil)
var _ execution.EventSource = (*Adapter)(nil)
var _ execution.TrackedEventSource = (*Adapter)(nil)

// threadID: Codex thread ids are UUIDs (v7 for new threads).
var threadID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (a *Adapter) valid(ref execution.SessionRef) bool {
	return ref.ConnectionID == a.connection && threadID.MatchString(ref.ExternalSessionID)
}

func (a *Adapter) ref(id string) execution.SessionRef {
	return execution.SessionRef{ConnectionID: a.connection, ExternalSessionID: id}
}

// Health connects to the daemon (starting it when needed) and checks the
// login. Identity is the Codex home the daemon serves.
func (a *Adapter) Health(ctx context.Context) execution.Health {
	a.mu.Lock()
	if !a.healthAt.IsZero() && a.now().Sub(a.healthAt) < healthTTL {
		h := a.health
		a.mu.Unlock()
		return h
	}
	a.mu.Unlock()
	h := execution.Health{CheckedAt: a.now().UTC()}
	p, err := a.client.Probe(ctx)
	switch {
	case err != nil:
		h.Reason = Problem(err)
	case !p.SignedIn():
		h.Identity = p.CodexHome
		h.Reason = signedOut
	default:
		h.Available, h.Identity = true, p.CodexHome
	}
	a.mu.Lock()
	a.health, a.healthAt = h, a.now()
	a.mu.Unlock()
	return h
}

const signedOut = "Codex isn't signed in. Run codex login, then connect again."

// Problem is the user-facing sentence for a failure to reach Codex.
func Problem(err error) string {
	var down *DaemonDownError
	switch {
	case errors.Is(err, ErrNotInstalled):
		return "Codex CLI not found (" + strings.TrimPrefix(err.Error(), ErrNotInstalled.Error()+": ") + "). Install Codex or set its path."
	case errors.As(err, &down):
		return down.Reason
	case unsupported(err):
		return "This Codex version lacks an app-server method Stage uses (" + err.Error() + "). Update Codex."
	}
	return "Codex is unreachable: " + err.Error()
}

// Permission presets: Codex's approval policy and sandbox, as its own
// /approvals menu pairs them.
type permission struct {
	ID, Label, Approval, Sandbox string
}

var permissions = []permission{
	{ID: "read-only", Label: "Read only", Approval: "on-request", Sandbox: "read-only"},
	{ID: "auto", Label: "Auto", Approval: "on-request", Sandbox: "workspace-write"},
	{ID: "full-access", Label: "Full access", Approval: "never", Sandbox: "danger-full-access"},
}

func permissionFor(id string) (permission, bool) {
	if id == "" {
		id = "auto"
	}
	i := slices.IndexFunc(permissions, func(p permission) bool { return p.ID == id })
	if i < 0 {
		return permission{}, false
	}
	return permissions[i], true
}

// effortOption is the per-model reasoning effort option.
const effortOption = "effort"

var reasoningEffortLabels = map[string]string{
	"none": "None", "minimal": "Minimal", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high",
}

var available = execution.Availability{Available: true}

// ActionArchive archives a tracked thread in Codex (thread/archive). It is
// user-triggered; the closure reaches Stage through observation.
const ActionArchive = "archive"

var archiveAction = execution.Action{
	ID: ActionArchive, Label: "Archive in Codex", Target: execution.TargetSession,
	Confirm:      "Codex archives this session. If this connection infers acceptance from harness closure, Stage completes the task.",
	Callers:      []execution.Caller{execution.CallerUser, execution.CallerAgent},
	Availability: available,
}

// Features reads Codex's model catalog (cached a minute).
func (a *Adapter) Features(ctx context.Context) (execution.Capabilities, error) {
	link, connectErr := a.client.connect(ctx)
	if connectErr != nil {
		if ctx.Err() != nil {
			return execution.Capabilities{}, ctx.Err()
		}
		c := execution.Capabilities{Operations: make(map[execution.Op]execution.Availability)}
		for _, op := range execution.Ops {
			c.Operations[op] = execution.Availability{Reason: Problem(connectErr)}
		}
		c.Operations[execution.OpQueue] = execution.Availability{Reason: queueUnavailable}
		return c, nil
	}
	ms, err := a.catalog(ctx)
	if err != nil {
		return execution.Capabilities{}, err
	}
	c := execution.Capabilities{
		SecretRequests: execution.Availability{Reason: "Codex approval watches can resume independently of launch."},
		Operations: map[execution.Op]execution.Availability{
			execution.OpLaunch: available, execution.OpStop: available, execution.OpReply: available, execution.OpAttention: available,
			execution.OpImages:          available,
			execution.OpRespond:         a.client.respondAvailability(),
			execution.OpSend:            a.client.interactionAvailability(ctx, link, "Update Codex to send from Stage.", "turn/start", "thread/resume", "thread/turns/list"),
			execution.OpSteer:           a.client.interactionAvailability(ctx, link, "Update Codex to steer from Stage.", "turn/steer", "thread/turns/list"),
			execution.OpQueue:           {Reason: queueUnavailable},
			execution.OpActivity:        a.client.interactionAvailability(ctx, link, "Update Codex to read recent activity in Stage.", "thread/items/list"),
			execution.OpQueueManage:     {Reason: queueManageUnavailable},
			execution.OpQueueEdit:       {Reason: queueManageUnavailable},
			execution.OpQueueReorder:    {Reason: queueManageUnavailable},
			execution.OpSessionRename:   available,
			execution.OpWorkspaceAdd:    available,
			execution.OpDirectoryBrowse: available,
			execution.OpSessionList:     {Reason: "Codex does not report sessions started outside Stage."},
		},
		Actions:          []execution.Action{archiveAction},
		WorkspaceSources: []execution.WorkspaceSource{trustSource},
	}
	for _, p := range permissions {
		c.Permissions = append(c.Permissions, execution.Choice{ID: p.ID, Label: p.Label, Availability: available})
	}
	for _, m := range ms {
		if m.Hidden || m.ID == "" {
			continue
		}
		label := m.DisplayName
		if label == "" {
			label = m.ID
		}
		em := execution.Model{Choice: execution.Choice{ID: m.ID, Label: label, Availability: available}, Group: "Codex"}
		if len(m.SupportedReasoningEfforts) > 0 {
			opt := execution.Option{ID: effortOption, Kind: execution.OptionChoice, Label: "Reasoning effort", ValueLabels: make(map[string]string)}
			for _, e := range m.SupportedReasoningEfforts {
				opt.Values = append(opt.Values, execution.StringValue(e.ReasoningEffort))
				if label := reasoningEffortLabels[e.ReasoningEffort]; label != "" {
					opt.ValueLabels[e.ReasoningEffort] = label
				}
			}
			if m.DefaultReasoningEffort != "" {
				d := execution.StringValue(m.DefaultReasoningEffort)
				opt.Default = &d
			}
			em.Options = []execution.Option{opt}
		}
		c.Models = append(c.Models, em)
	}
	return c, nil
}

func (a *Adapter) catalog(ctx context.Context) ([]model, error) {
	a.mu.Lock()
	if !a.modelsAt.IsZero() && a.now().Sub(a.modelsAt) < modelsTTL {
		ms, err := a.models, a.modelsErr
		a.mu.Unlock()
		return ms, err
	}
	a.mu.Unlock()
	var all []model
	var cursor *string
	for range 20 {
		var page modelsPage
		params := map[string]any{"limit": 100}
		if cursor != nil {
			params["cursor"] = *cursor
		}
		if err := a.client.call(ctx, "model/list", params, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	a.mu.Lock()
	a.models, a.modelsAt, a.modelsErr = all, a.now(), nil
	a.mu.Unlock()
	return all, nil
}

// Workspaces are the directories trusted in Codex (config projects), local
// to the machine. One inside a Git checkout is importable, which the
// machine's ops decide (ImportInCheckout); others stay manual-bind only.
// Codex reports no archive or activity for them.
func (a *Adapter) Workspaces(ctx context.Context) ([]execution.WorkspaceInfo, error) {
	res, err := a.readConfig(ctx, false)
	if err != nil {
		return nil, err
	}
	projects, err := projectTrust(res.Config)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(projects))
	for p, level := range projects {
		if level == trustTrusted && filepath.IsAbs(p) {
			paths = append(paths, filepath.Clean(p))
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)
	out := make([]execution.WorkspaceInfo, 0, len(paths))
	for _, p := range paths {
		out = append(out, workspace(ctx, p))
	}
	return out, nil
}

const trustTrusted = "trusted"

// readConfig reads the effective config (config/read), with its layers
// when layers is set.
func (a *Adapter) readConfig(ctx context.Context, layers bool) (configResponse, error) {
	var res configResponse
	params := map[string]any{}
	if layers {
		params["includeLayers"] = true
	}
	if err := a.client.call(ctx, "config/read", params, &res); err != nil {
		return res, err
	}
	if res.Config == nil {
		return res, errors.New("codex config/read: missing config")
	}
	return res, nil
}

// projectTrust maps each configured project path, as Codex keys it, to its
// trust level.
func projectTrust(config map[string]json.RawMessage) (map[string]string, error) {
	var projects map[string]struct {
		TrustLevel string `json:"trust_level"`
	}
	if raw, ok := config["projects"]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &projects); err != nil {
			return nil, fmt.Errorf("codex config projects: %w", err)
		}
	}
	out := make(map[string]string, len(projects))
	for p, v := range projects {
		out[p] = v.TrustLevel
	}
	return out, nil
}

// workspace describes a trusted directory.
func workspace(ctx context.Context, dir string) execution.WorkspaceInfo {
	w := execution.WorkspaceInfo{ID: dir, Title: title(dir), WorkspaceRoot: dir, Local: true, ImportIf: execution.ImportInCheckout}
	op := startuptrace.Begin(ctx, "discovery", "codex.WorkspaceStat", dir)
	info, err := os.Stat(dir)
	op.End(err, "")
	if err == nil {
		t := info.ModTime().UTC()
		w.CreatedAt, w.UpdatedAt = t, t
	}
	return w
}

// title is the directory's name, or parent/name for main, master or trunk.
func title(dir string) string {
	base := filepath.Base(dir)
	if base == string(filepath.Separator) || base == "." {
		return dir
	}
	switch base {
	case "main", "master", "trunk":
		if parent := filepath.Base(filepath.Dir(dir)); parent != string(filepath.Separator) && parent != "." {
			return parent + "/" + base
		}
	}
	return base
}

// resumeIn is the resume command run from the thread's directory.
func (a *Adapter) resumeIn(dir, id string) string {
	cmd := shellQuote(a.command) + " resume " + id
	if dir == "" {
		return cmd
	}
	return "cd " + shellQuote(dir) + " && " + cmd
}

// shellQuote quotes s for a POSIX shell unless it is plainly safe.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:@%+=,") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ResolveLink accepts a thread id, or a `codex resume <id>` command. An
// ephemeral thread has no history. A thread another harness started is
// refused by the coordinator (its observed origin).
func (a *Adapter) ResolveLink(ctx context.Context, s string) (execution.SessionRef, error) {
	fields := strings.Fields(s)
	id := ""
	if len(fields) > 0 {
		id = strings.ToLower(fields[len(fields)-1])
	}
	ref := a.ref(id)
	if !a.valid(ref) {
		return execution.SessionRef{}, errors.New("paste a Codex thread id (codex resume <id>)")
	}
	var res threadResponse
	if err := a.client.call(ctx, "thread/read", map[string]any{"threadId": id}, &res); err != nil {
		if notLoaded(err) {
			return execution.SessionRef{}, execution.ErrNotFound
		}
		return execution.SessionRef{}, err
	}
	switch {
	case res.Thread.ID != id:
		return execution.SessionRef{}, errors.New("codex returned a different thread")
	case res.Thread.Ephemeral:
		return execution.SessionRef{}, errors.New("this Codex thread is ephemeral: it keeps no history Stage can follow")
	case res.Thread.ParentThreadID != nil && *res.Thread.ParentThreadID != "":
		return execution.SessionRef{}, errors.New("this is a Codex subagent thread; link its parent thread")
	}
	return ref, nil
}

func (a *Adapter) SecretProposals(ref execution.SessionRef) execution.Availability {
	if a.valid(ref) {
		return execution.Availability{Available: true}
	}
	return execution.Availability{Reason: "The session does not belong to this connection."}
}
