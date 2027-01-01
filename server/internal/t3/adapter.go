package t3

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// Adapter exposes retained Stage operations, not the T3 protocol surface.
type Adapter struct {
	Client       Client
	ConnectionID int64
	replies      sync.Map
	asked        askedRequests
	names        catalogNames
}

// NewAdapter is the adapter of the original T3 connection (tests).
func NewAdapter(c Client) *Adapter { return &Adapter{Client: c, ConnectionID: 1} }

// NewConnectionAdapter scopes c to one T3 connection: every session it
// observes or launches belongs to that connection.
func NewConnectionAdapter(c Client, id int64) *Adapter { return &Adapter{Client: c, ConnectionID: id} }
func (a *Adapter) Health(ctx context.Context) execution.Health {
	st := a.Client.Status(ctx)
	if !st.HasToken {
		// Not paired: never contacted in the background.
		return execution.Health{Availability: execution.Availability{Reason: "T3 is not connected. Connect it in Machines."}, Identity: st.EnvironmentID}
	}
	p := a.Client.Probe(ctx)
	reason := ""
	ok := st.Connected && p.Reachable
	if !ok {
		reason = "T3 is unavailable. Check its connection in Machines."
	}
	return execution.Health{Availability: execution.Availability{Available: ok, Reason: reason}, Identity: st.EnvironmentID, CheckedAt: p.CheckedAt}
}
func (a *Adapter) Workspaces(ctx context.Context) ([]execution.WorkspaceInfo, error) {
	return a.Client.ListProjects(ctx)
}
func ModelKey(provider, model string) string {
	b, _ := json.Marshal([2]string{provider, model})
	return string(b)
}

// threadConfig is the execution config a thread reports.
func threadConfig(provider, model string, opts []execution.ModelOption, permission, mode string) execution.Config {
	key := ""
	if provider != "" && model != "" {
		key = ModelKey(provider, model)
	}
	return execution.Config{Model: key, Options: opts, Permission: permission, Mode: mode}
}
func decodeModelKey(key string) (string, string, error) {
	var pair []string
	if err := json.Unmarshal([]byte(key), &pair); err != nil || len(pair) != 2 || pair[0] == "" || pair[1] == "" {
		return "", "", errors.New("invalid T3 model selection; choose a model from the catalog")
	}
	return pair[0], pair[1], nil
}

var effortLabels = map[string]string{
	"none": "None", "minimal": "Minimal", "low": "Low", "medium": "Medium", "high": "High", "xhigh": "Extra high", "max": "Maximum",
}

// optionLabel words a T3 option id: "serviceTier" and "service_tier" read "Service tier"; an acronym stays ("HTTP").
func optionLabel(id string) string {
	var words []string
	var word []rune
	runes := []rune(id)
	flush := func() {
		if len(word) > 0 {
			words = append(words, string(word))
			word = nil
		}
	}
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == ' ':
			flush()
			continue
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]) ||
			unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1])):
			flush()
		}
		word = append(word, r)
	}
	flush()
	for i, w := range words {
		if len(w) > 1 && strings.ToUpper(w) == w {
			continue
		}
		w = strings.ToLower(w)
		if i == 0 {
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			w = string(r)
		}
		words[i] = w
	}
	return strings.Join(words, " ")
}

func (a *Adapter) Features(ctx context.Context) (execution.Capabilities, error) {
	c, err := a.Client.Capabilities(ctx)
	if err != nil {
		return execution.Capabilities{}, err
	}
	yes := execution.Availability{Available: true}
	out := execution.Capabilities{Operations: map[execution.Op]execution.Availability{}, Models: []execution.Model{}}
	out.SecretRequests = execution.Availability{Reason: "T3 pins the launched thread without a private run channel."}
	for _, op := range []execution.Op{execution.OpLaunch, execution.OpStop, execution.OpReply, execution.OpAttention, execution.OpImages, execution.OpSessionRename} {
		out.Operations[op] = yes
	}
	out.Operations[execution.OpWorkspaceAdd] = yes
	declare := func(op execution.Op, verb string, tools ...string) {
		for _, tool := range tools {
			if !slices.Contains(c.Tools, tool) {
				out.Operations[op] = execution.Availability{Reason: "Update T3 to " + verb + " in Stage."}
				return
			}
		}
		out.Operations[op] = yes
	}
	declare(execution.OpRespond, "answer questions", "t3_pending_request")
	declare(execution.OpSend, "send", "t3_thread_send", "t3_thread_read")
	declare(execution.OpSteer, "steer", "t3_thread_send", "t3_thread_read")
	declare(execution.OpQueue, "queue", "t3_thread_send", "t3_thread_read")
	declare(execution.OpQueueManage, "manage queued messages", queueTool, "t3_thread_read")
	declareQueueAction := func(op execution.Op, verb, action string) {
		if !slices.Contains(c.Tools, queueTool) || !slices.Contains(c.QueueActions, action) {
			out.Operations[op] = execution.Availability{Reason: "Update T3 to " + verb + " in Stage."}
			return
		}
		out.Operations[op] = yes
	}
	declareQueueAction(execution.OpQueueEdit, "edit queued messages", "edit")
	declareQueueAction(execution.OpQueueReorder, "reorder queued messages", "reorder")
	declare(execution.OpActivity, "see recent activity", "t3_thread_read")
	out.Operations[execution.OpDirectoryBrowse] = execution.Availability{Reason: "T3 does not expose folder browsing to Stage; type the path."}
	out.Operations[execution.OpSessionList] = yes
	out.WorkspaceSources = workspaceSources()
	for _, mode := range []string{"approval-required", "auto-accept-edits", "auto", "full-access"} {
		out.Permissions = append(out.Permissions, execution.Choice{ID: mode, Label: mode, Availability: yes})
	}
	for _, mode := range []string{"default", "plan"} {
		out.Modes = append(out.Modes, execution.Choice{ID: mode, Label: mode, Availability: yes})
	}
	out.Options = launchOptions()
	out.Actions = append(sessionActions(), projectActions()...)
	for _, p := range c.Providers {
		av := yes
		if len(p.Constraints) > 0 {
			av = execution.Availability{Reason: strings.Join(p.Constraints, "; ")}
		}
		for _, m := range p.Models {
			label := m.Label
			if label == "" {
				label = m.ID
			}
			group := p.DisplayName
			if group == "" {
				group = p.ProviderInstanceID
			}
			model := execution.Model{Choice: execution.Choice{ID: ModelKey(p.ProviderInstanceID, m.ID), Label: label, Availability: av}, Group: group, Options: []execution.Option{}}
			taken := map[string]bool{}
			for _, o := range out.Options {
				taken[o.ID] = true
			}
			for _, o := range m.Options {
				opt := execution.Option{ID: o.ID, Values: o.Values, Default: o.Default}
				// T3's catalog is passed through: an option that collides with a
				// launch option or another of the model's, or that is malformed
				// (a default it does not take), is left out rather than making
				// every launch on this connection fail.
				if taken[o.ID] || opt.Declared() != nil {
					continue
				}
				taken[o.ID] = true
				// T3 sends ids only; a readable label keeps "serviceTier" from reading as SERVICETIER.
				opt.Label = optionLabel(o.ID)
				if o.ID == "effort" || o.ID == "reasoningEffort" {
					opt.Label = "Effort"
					if o.ID == "reasoningEffort" {
						opt.Label = "Reasoning effort"
					}
					opt.ValueLabels = make(map[string]string)
					for _, value := range o.Values {
						if label := effortLabels[value.Str]; label != "" {
							opt.ValueLabels[value.Str] = label
						}
					}
				}
				model.Options = append(model.Options, opt)
			}
			// Unreported runtime modes leave Permissions nil: the model inherits the harness list.
			if p.RuntimeModes != nil {
				model.Permissions = []execution.Choice{}
			}
			for _, mode := range p.RuntimeModes {
				model.Permissions = append(model.Permissions, execution.Choice{ID: string(mode), Label: string(mode), Availability: av})
			}
			out.Models = append(out.Models, model)
		}
	}
	return out, nil
}
func (a *Adapter) validate(ctx context.Context, in execution.Intent) error {
	c, err := a.Features(ctx)
	if err != nil {
		return err
	}
	launch, modelOpts := splitOptions(in.Config.Options)
	if err := c.ValidateConfig(execution.Config{Options: launch}); err != nil {
		return &execution.Rejected{Reason: err.Error()}
	}
	if err := validRefs(in.Config); err != nil {
		return &execution.Rejected{Reason: err.Error()}
	}
	if _, err := workspaceStrategy(in.Config); err != nil {
		return &execution.Rejected{Reason: err.Error()}
	}
	if in.Config.Model == "" && len(modelOpts) > 0 {
		return &execution.Rejected{Reason: "Choose a model before setting model options."}
	}
	if in.Config.Model == "" && in.Config.Permission != "" && !slices.Contains([]string{"approval-required", "auto-accept-edits", "auto", "full-access"}, in.Config.Permission) {
		return &execution.Rejected{Reason: "Permission mode is unavailable. Choose a supported mode."}
	}
	if in.Config.Model != "" {
		idx := slices.IndexFunc(c.Models, func(m execution.Model) bool { return m.ID == in.Config.Model })
		if idx < 0 {
			return &execution.Rejected{Reason: "Selected model is unavailable. Choose another model."}
		}
		m := c.Models[idx]
		if !m.Available {
			return &execution.Rejected{Reason: m.Reason}
		}
		if in.Config.Permission != "" && !slices.ContainsFunc(c.PermissionsFor(m), func(p execution.Choice) bool { return p.ID == in.Config.Permission && p.Available }) {
			return &execution.Rejected{Reason: "Selected permission mode is unavailable for this model. Choose a supported mode."}
		}
		for _, opt := range modelOpts {
			if !slices.ContainsFunc(m.Options, func(o execution.Option) bool { return o.ID == opt.ID && slices.Contains(o.Values, opt.Value) }) {
				return &execution.Rejected{Reason: "Model option " + opt.ID + " is unavailable. Choose a supported value."}
			}
		}
	}
	if in.Config.Mode != "" && !slices.ContainsFunc(c.Modes, func(m execution.Choice) bool { return m.ID == in.Config.Mode }) {
		return &execution.Rejected{Reason: "Interaction mode is unavailable. Choose a supported mode."}
	}
	return nil
}

func (d ThreadDetail) Observation() execution.Observation {
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	if d.UpdatedAt.IsZero() {
		d.UpdatedAt = d.CreatedAt
	}
	if d.SettledAt != nil && d.SettledAt.After(d.UpdatedAt) {
		d.UpdatedAt = *d.SettledAt
	}
	state := "idle"
	status := d.Status
	// T3 reports the newest run, even a queued follow-up cancelled before it
	// started. Such a run did no work, so the newest other run decides.
	last := max(0, slices.IndexFunc(d.RecentRuns, func(r Run) bool {
		return r.StartedAt != nil || (r.Status != StatusCancelled && r.Status != StatusRolledBack)
	}))
	switch {
	case len(d.RecentRuns) == 0:
	case status == StatusIdle, last > 0 && (status == StatusCancelled || status == StatusRolledBack):
		status = d.RecentRuns[last].Status
	default:
		last = 0
	}
	switch status {
	case StatusPreparing, StatusQueued, StatusStarting, StatusRunning, StatusWaiting:
		state = "running"
	case StatusCompleted:
		state = "done"
	case StatusFailed:
		state = "failed"
	case StatusInterrupted:
		state = "interrupted"
	case StatusCancelled, StatusRolledBack:
		state = "cancelled"
	case StatusIdle:
		// Idle after a run (no run active, a latest run known) or settled:
		// the run finished. Idle without either never ran.
		if d.Settled || d.LatestRunID != "" {
			state = "done"
		}
	default:
		state = "unknown"
	}
	if d.ActiveRunID != "" {
		state = "running"
	}
	if d.PendingRequestCount > 0 {
		state = "needs_input"
	}
	o := execution.Observation{
		Session:     execution.SessionRef{ConnectionID: 1, ExternalSessionID: d.ThreadID},
		Project:     d.ProjectID,
		Title:       d.Title,
		State:       state,
		Active:      state == "running" || state == "needs_input",
		Archived:    d.Archived,
		Child:       d.RelationshipToParent == "subagent",
		Branch:      strings.TrimSpace(d.Branch),
		Directory:   d.WorktreePath,
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
		ExecutionID: d.LatestRunID,
		Config:      threadConfig(d.ProviderInstanceID, d.Model, nil, string(d.RuntimeMode), string(d.InteractionMode)),
	}
	if d.ParentThreadID != "" {
		o.Parent = &execution.SessionRef{ConnectionID: 1, ExternalSessionID: d.ParentThreadID}
	}
	if d.Settled {
		o.Closed = &execution.Closure{Signal: execution.ClosedSettled}
	}
	o.Actions = d.actionStates(o.State)
	if len(d.RecentRuns) > 0 {
		o.EndedAt = d.RecentRuns[last].CompletedAt
		old := d.RecentRuns[len(d.RecentRuns)-1]
		switch {
		case d.RunCount > len(d.RecentRuns) && !d.CreatedAt.IsZero():
			o.StartedAt = &d.CreatedAt
		case old.StartedAt != nil:
			o.StartedAt = old.StartedAt
		case !old.RequestedAt.IsZero():
			o.StartedAt = &old.RequestedAt
		}
	}
	return o
}
func (t Thread) Observation() execution.Observation { return (ThreadDetail{Thread: t}).Observation() }
func Observations(ts []Thread) []execution.Observation {
	out := make([]execution.Observation, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Observation())
	}
	return out
}
func (a *Adapter) Observe(ctx context.Context, ref execution.SessionRef) (execution.Observation, error) {
	if ref.ConnectionID != a.ConnectionID {
		return execution.Observation{}, execution.ErrUnavailable
	}
	d, err := a.Client.ReadThread(ctx, ref.ExternalSessionID)
	if errors.Is(err, ErrNotFound) {
		return execution.Observation{}, execution.ErrNotFound
	}
	if err != nil {
		return execution.Observation{}, err
	}
	if d.ThreadID != ref.ExternalSessionID {
		return execution.Observation{}, errors.New("T3 returned a different session")
	}
	o := d.Observation()
	o.Session = ref
	if o.Parent != nil {
		o.Parent.ConnectionID = ref.ConnectionID
	}
	o.Links = a.sessionLinks(ctx, ref)
	o.Facts = a.facts(ctx, d)
	if err = o.Valid(); err != nil {
		return o, err
	}
	mode := execution.SessionReadModeFrom(ctx)
	if mode == execution.SessionReadPreview || mode == execution.SessionReadProposal {
		return o, nil
	}
	cached, found := a.replies.Load(d.ThreadID)
	if (!o.Active || o.State == "needs_input") && (mode == execution.SessionReadConfirm || !found || cached != d.UpdatedAt) {
		r, e := a.Client.LatestReply(ctx, LatestReplyInput{ThreadID: d.ThreadID, MaxChars: 4000, ItemCount: d.ItemCount})
		if e == nil {
			o.Reply = &r
		}
		// The tracking transaction can still roll back. Leave the next
		// polling read free to fetch this reply again.
		if mode == "" && (e == nil || errors.Is(e, ErrNoReply)) {
			a.replies.Store(d.ThreadID, d.UpdatedAt)
		}
	}
	return o, nil
}
func (a *Adapter) Stop(ctx context.Context, ref execution.SessionRef) error {
	if ref.ConnectionID != a.ConnectionID {
		return execution.ErrUnavailable
	}
	return a.Client.Interrupt(ctx, ref.ExternalSessionID)
}

// RenameSession renames the thread (t3_thread_update rename).
func (a *Adapter) RenameSession(ctx context.Context, ref execution.SessionRef, title string) error {
	if ref.ConnectionID != a.ConnectionID {
		return execution.ErrUnavailable
	}
	return a.Client.RenameThread(ctx, ref.ExternalSessionID, title)
}

func (a *Adapter) Attention(ctx context.Context) ([]execution.SessionRef, error) {
	out := []execution.SessionRef{}
	err := a.activeThreads(ctx, func(t Thread) bool {
		out = append(out, execution.SessionRef{ConnectionID: a.ConnectionID, ExternalSessionID: t.ThreadID})
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// activeThreads calls each for every top-level thread T3 has work on, until
// it returns false.
func (a *Adapter) activeThreads(ctx context.Context, each func(Thread) bool) error {
	var cursor *int
	settled := false
	for range 10000 {
		p, err := a.Client.ListThreads(ctx, ListThreadsInput{AllProjects: true, Statuses: []ThreadStatus{StatusPreparing, StatusQueued, StatusStarting, StatusRunning, StatusWaiting}, Settled: &settled, Limit: 100, Cursor: cursor})
		if err != nil {
			return err
		}
		for _, t := range p.Threads {
			if t.RelationshipToParent != "subagent" && !each(t) {
				return nil
			}
		}
		if p.NextCursor == nil {
			return nil
		}
		if cursor != nil && *p.NextCursor <= *cursor {
			return errors.New("T3 attention cursor did not advance")
		}
		cursor = p.NextCursor
	}
	return errors.New("T3 attention limit exceeded")
}

// ActiveSessions lists the active threads, whoever started them. T3's list
// has no worktree, so Directory is the project's.
func (a *Adapter) ActiveSessions(ctx context.Context) (execution.ActiveSessions, error) {
	var (
		threads []Thread
		out     execution.ActiveSessions
	)
	err := a.activeThreads(ctx, func(t Thread) bool {
		if len(threads) == execution.MaxActiveSessions {
			out.Truncated = true
			return false
		}
		threads = append(threads, t)
		return true
	})
	if err != nil || len(threads) == 0 {
		return out, err
	}
	// A failed project list only leaves the folders out.
	roots := map[string]string{}
	if projects, err := a.Client.ListProjects(ctx); err == nil {
		for _, p := range projects {
			roots[p.ID] = p.WorkspaceRoot
		}
	}
	env := a.Client.Status(ctx).EnvironmentID
	for _, t := range threads {
		o := t.Observation()
		out.Sessions = append(out.Sessions, execution.ActiveSession{
			ID: t.ThreadID, Title: t.Title, NeedsInput: o.State == "needs_input", Directory: roots[t.ProjectID],
			Links:     execution.Links{Web: a.webThreadURL(env, t.ThreadID), Native: AppThreadURL(env, t.ThreadID)},
			CreatedAt: o.CreatedAt, UpdatedAt: o.UpdatedAt,
		})
	}
	return out, nil
}
func (a *Adapter) sessionLinks(ctx context.Context, ref execution.SessionRef) execution.Links {
	if ref.ConnectionID != a.ConnectionID {
		return execution.Links{}
	}
	env := a.Client.Status(ctx).EnvironmentID
	return execution.Links{Web: a.webThreadURL(env, ref.ExternalSessionID), Native: AppThreadURL(env, ref.ExternalSessionID)}
}

func (a *Adapter) webThreadURL(env, id string) string {
	switch c := a.Client.(type) {
	case interface{ PublicURL() string }:
		return WebThreadURL(c.PublicURL(), env, id)
	case interface{ WebBase() string }: // the fake (T3_FAKE)
		return WebThreadURL(c.WebBase(), env, id)
	}
	return ""
}

type launchCheckpoint struct {
	Hold        string       `json:"hold,omitempty"`
	Scope       string       `json:"scope"`
	Environment string       `json:"environment"`
	Expected    string       `json:"expected"`
	Sent        bool         `json:"sent"`
	Uploads     []Attachment `json:"uploads"`
}
type launchScopeClient interface {
	LaunchScope(context.Context, string) (scope, environment, expected string, err error)
	LaunchPinned(context.Context, LaunchInput, string, string) (LaunchResult, error)
}

func (a *Adapter) Launch(ctx context.Context, in execution.Intent, checkpoint execution.Checkpoint, save execution.SaveCheckpoint) (execution.Observation, error) {
	var cp launchCheckpoint
	if checkpoint.Version != 0 {
		if checkpoint.Version != 1 {
			return execution.Observation{}, errors.New("unsupported launch checkpoint")
		}
		if err := json.Unmarshal(checkpoint.Data, &cp); err != nil {
			return execution.Observation{}, err
		}
	}
	if checkpoint.Version != 0 && (cp.Scope == "" || cp.Environment == "") {
		return execution.Observation{}, errors.New("Launch identity is incomplete. Link the existing session.")
	}
	if cp.Hold != "" {
		return execution.Observation{}, errors.New(cp.Hold)
	}
	scoped, ok := a.Client.(launchScopeClient)
	if !ok {
		return execution.Observation{}, errors.New("T3 client cannot guarantee launch identity")
	}
	scope, environment, expected, err := scoped.LaunchScope(ctx, in.RequestID)
	if err != nil {
		return execution.Observation{}, err
	}
	if cp.Environment != "" && cp.Environment != environment {
		return execution.Observation{}, errors.New("T3 environment changed. Link the existing session; this launch will not be replayed.")
	}
	if cp.Sent && cp.Expected != "" {
		o, e := a.Observe(ctx, execution.SessionRef{ConnectionID: in.ConnectionID, ExternalSessionID: cp.Expected})
		if e == nil {
			if o.Project != in.Project {
				return o, errors.New("recovered session has a different project")
			}
			return o, nil
		}
		if !errors.Is(e, execution.ErrNotFound) {
			return o, e
		}
	}
	if cp.Scope != "" && (cp.Scope != scope || cp.Environment != environment) {
		return execution.Observation{}, errors.New("T3 identity changed. Link the existing session; this launch will not be replayed.")
	}
	if cp.Scope == "" {
		if err = a.validate(ctx, in); err != nil {
			return execution.Observation{}, err
		}
		cp = launchCheckpoint{Scope: scope, Environment: environment, Expected: expected}
	}
	persist := func() error {
		b, e := json.Marshal(cp)
		if e != nil {
			return e
		}
		return save(ctx, execution.Checkpoint{Version: 1, Data: b})
	}
	if err = persist(); err != nil {
		return execution.Observation{}, err
	}
	// Pending uploads are adapter checkpoints. An upload without a recorded ID
	// expires harmlessly; no execution is dispatched until all IDs are durable.
	for len(cp.Uploads) < len(in.Images) {
		img := in.Images[len(cp.Uploads)]
		att, e := a.Client.UploadAttachment(ctx, UploadInput{Name: img.Name, MimeType: img.MimeType, Data: img.Data})
		if e != nil {
			return execution.Observation{}, e
		}
		cp.Uploads = append(cp.Uploads, att)
		if e = persist(); e != nil {
			return execution.Observation{}, e
		}
	}
	var model *ModelSelection
	if in.Config.Model != "" {
		provider, name, e := decodeModelKey(in.Config.Model)
		if e != nil {
			return execution.Observation{}, &execution.Rejected{Reason: e.Error()}
		}
		_, modelOpts := splitOptions(in.Config.Options)
		model = &ModelSelection{InstanceID: provider, Model: name, Options: modelOpts}
	}
	strategy, e := workspaceStrategy(in.Config)
	if e != nil {
		return execution.Observation{}, &execution.Rejected{Reason: e.Error()}
	}
	launch := LaunchInput{ProjectID: in.Project, Title: in.Title, Message: in.Prompt, ClientRequestID: in.RequestID, ModelSelection: model, RuntimeMode: RuntimeMode(in.Config.Permission), InteractionMode: InteractionMode(in.Config.Mode), Attachments: cp.Uploads, Workspace: &strategy}
	cp.Sent = true
	if err = persist(); err != nil {
		return execution.Observation{}, err
	}
	var out LaunchResult
	if cp.Scope == "fake" {
		out, err = a.Client.LaunchThread(ctx, launch)
	} else {
		out, err = scoped.LaunchPinned(ctx, launch, cp.Scope, cp.Environment)
	}
	if err != nil {
		var te *ToolError
		if errors.As(err, &te) && te.Code == "invalid_request" && strings.Contains(te.Message, "No thread was created") {
			for _, att := range cp.Uploads {
				_ = a.Client.DiscardAttachment(ctx, att.ID)
			}
			return execution.Observation{}, &execution.Rejected{Reason: te.Message}
		}
		return execution.Observation{}, err
	}
	if out.ThreadID == "" || out.ProjectID != in.Project || cp.Expected != "" && out.ThreadID != cp.Expected {
		cp.Hold = "T3 returned a conflicting or malformed launch identity. Link the existing session."
		if e := persist(); e != nil {
			return execution.Observation{}, e
		}
		return execution.Observation{}, errors.New(cp.Hold)
	}
	cp.Expected = out.ThreadID
	if err = persist(); err != nil {
		return execution.Observation{}, err
	}
	ref := execution.SessionRef{ConnectionID: in.ConnectionID, ExternalSessionID: out.ThreadID}
	o, err := a.Observe(ctx, ref)
	if err == nil {
		return o, nil
	}
	now := time.Now().UTC()
	return execution.Observation{Session: ref, Project: in.Project, Title: in.Title, State: "running", Active: true, CreatedAt: now, UpdatedAt: now, ExecutionID: out.RunID, Links: a.sessionLinks(ctx, ref)}, nil
}

var (
	_ execution.Adapter        = (*Adapter)(nil)
	_ execution.SessionNamer   = (*Adapter)(nil)
	_ execution.WorkspaceAdder = (*Adapter)(nil)
)

func (a *Adapter) ResolveLink(ctx context.Context, raw string) (execution.SessionRef, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return execution.SessionRef{}, errors.New("Paste a T3 session link.")
	}
	env := a.Client.Status(ctx).EnvironmentID
	id := ""
	if u.Scheme == "t3code" && u.Host == "threads" {
		parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
		if len(parts) == 2 && parts[0] == url.PathEscape(env) {
			id = parts[1]
		}
	} else {
		base := a.webThreadURL(env, "stage-link-placeholder")
		b, e := url.Parse(base)
		if e == nil && base != "" && strings.EqualFold(u.Scheme, b.Scheme) && strings.EqualFold(u.Host, b.Host) {
			prefix := strings.TrimSuffix(b.EscapedPath(), "stage-link-placeholder")
			if strings.HasPrefix(u.EscapedPath(), prefix) {
				id = strings.TrimPrefix(u.EscapedPath(), prefix)
			}
		}
	}
	if id == "" || strings.Contains(id, "/") {
		return execution.SessionRef{}, errors.New("Use a session link from the connected T3 environment.")
	}
	decoded, err := url.PathUnescape(id)
	if err != nil {
		return execution.SessionRef{}, errors.New("Invalid session link.")
	}
	return execution.SessionRef{ConnectionID: a.ConnectionID, ExternalSessionID: decoded}, nil
}

func (a *Adapter) SecretProposals(ref execution.SessionRef) execution.Availability {
	if ref.ConnectionID == a.ConnectionID && ref.ExternalSessionID != "" {
		return execution.Availability{Available: true}
	}
	return execution.Availability{Reason: "The session does not belong to this connection."}
}
