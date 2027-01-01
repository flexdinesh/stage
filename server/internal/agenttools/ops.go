// Package agenttools is the agent interface to stage: operations over the
// REST client, exposed as MCP tools (stdio `stage mcp`, HTTP /mcp) and as
// CLI commands. Inputs and outputs are the tool schemas.
package agenttools

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// Ops runs agent operations against the REST API.
type Ops struct {
	Client *client.Client
	// Caller is the process's own caller context: the CLI's
	// STAGE_CALLER_SESSION and working directory. Empty for MCP servers.
	Caller agentctx.Caller
	// HarnessEnv reads this process's environment for the harness session
	// variable (harness.Attribution.Env, e.g. T3CODE_THREAD_ID): the
	// weakest caller source, for the CLI and stdio MCP (an agent's own
	// child process). Nil disables it (HTTP /mcp).
	HarnessEnv func(string) string

	harnessMu     sync.Mutex
	harnessCaller *harnessCaller
	// LocalFiles allows imagePaths (reads files on this host). False for
	// HTTP /mcp: the server cannot read the agent's files.
	LocalFiles bool
	// PollEvery is wait_task's poll interval (default 3s).
	PollEvery time.Duration
	// CLI is the installed CLI's name the guidance names (default "stage").
	CLI string
	// Profile selects the tools NewServer lists ("" is full, ADR 0028).
	Profile Profile
}

func (o *Ops) cli() string {
	if o.CLI == "" {
		return "stage"
	}
	return o.CLI
}

// CallerArgs override the environment's caller.
type CallerArgs struct {
	CallerSession *contract.SessionRef `json:"callerSession,omitempty" jsonschema:"your session: the Stage connectionId of your harness and your externalSessionId there (your launch instructions say where to find them)"`
	Cwd           string               `json:"cwd,omitempty" jsonschema:"your working directory for context only; never used to infer a project"`
}

// claimKey holds the per-call transport claim (harness request metadata or
// the Stage-Caller-Session header).
type claimKey struct{}

// CallerSession is the caller session this process resolves with no
// per-call arguments (STAGE_CALLER_SESSION, then the harness variable), or
// nil: the CLI names it to the server's own MCP endpoint.
func (o *Ops) CallerSession(ctx context.Context) (*contract.SessionRef, error) {
	c, err := o.caller(ctx, CallerArgs{})
	return c.Session, err
}

func (o *Ops) caller(ctx context.Context, a CallerArgs) (agentctx.Caller, error) {
	c, _, err := o.detectCaller(ctx, a)
	return c, err
}

// detectCaller reports harness context even if it cannot resolve a session.
func (o *Ops) detectCaller(ctx context.Context, a CallerArgs) (agentctx.Caller, bool, error) {
	c, h, err := o.resolveCaller(ctx, a)
	return c, c.Session != nil || h.detected, err
}

// resolveCaller is the caller and, when the harness session variable
// decided it (or failed to), what that variable told.
func (o *Ops) resolveCaller(ctx context.Context, a CallerArgs) (agentctx.Caller, harnessCaller, error) {
	claim, _ := ctx.Value(claimKey{}).(*contract.SessionRef)
	c, err := o.Caller.Resolve(a.CallerSession, a.Cwd, claim)
	if err != nil || c.Session != nil {
		return c, harnessCaller{}, err
	}
	h, err := o.fromHarnessEnv(ctx)
	if err != nil {
		return c, h, err
	}
	if h.session != nil {
		c.Session, c.Source = h.session, h.source
	}
	return c, h, nil
}

// reportingCaller is the caller and the reporter to send: the one given,
// else, when the harness session variable is set but its harness has no
// Stage connection here, that harness's name and the session id (ADR 0016
// "Reporters, sessions and evidence").
func (o *Ops) reportingCaller(ctx context.Context, a CallerArgs, given *ReporterArg) (agentctx.Caller, *contract.Reporter, error) {
	c, h, err := o.resolveCaller(ctx, a)
	if err != nil {
		return c, nil, err
	}
	if given != nil {
		r := contract.Reporter(*given)
		return c, &r, nil
	}
	if c.Session == nil {
		return c, h.unconnected, nil
	}
	return c, nil, nil
}

// harnessCaller is the caller derived from a harness's session variable,
// or why none was (warning).
type harnessCaller struct {
	session  *contract.SessionRef
	source   string
	warning  string
	detected bool
	// unconnected: the winning variable's harness has no connection on
	// this machine, or one to another instance that lacks the session; its
	// name and the session id stand in as the reporter.
	unconnected *contract.Reporter
}

// fromHarnessEnv derives the caller from the harness session variable set
// in this process's environment (harness.Attribution.Env), on that
// harness's active connection on this machine (resolved by the server).
// Several set: a candidate whose Attribution.Precedence.Owns matches wins
// (several owning: ambiguous); otherwise candidates whose Yields match drop
// out, and so does a wrapped candidate (Attribution.Origin) when a
// wrapper's variable is set or its origin variable names a wrapper
// (harness.Wraps); the one left wins. A derived session is cached for the
// process; several left, no connection or a connection whose harness does
// not have the session leave the caller unknown with a warning; none set or all yielded leave it unknown without one.
func (o *Ops) fromHarnessEnv(ctx context.Context) (harnessCaller, error) {
	if o.HarnessEnv == nil {
		return harnessCaller{}, nil
	}
	o.harnessMu.Lock()
	defer o.harnessMu.Unlock()
	if o.harnessCaller != nil {
		return *o.harnessCaller, nil
	}
	hs, err := o.Client.Harnesses(ctx)
	if client.IsStatus(err, http.StatusNotFound) || client.IsStatus(err, http.StatusForbidden) {
		// Shared server (#902): the server's machine is not this caller's
		// to manage (a member's agent without access to it, or a bare
		// socket's machine agent). Nothing on it can name the caller;
		// callerSession, STAGE_CALLER_SESSION and reporters still work.
		h := harnessCaller{}
		o.harnessCaller = &h
		return h, nil
	}
	if err != nil {
		return harnessCaller{}, err
	}
	var cands []envCandidate
	var wrapped []string
	for _, d := range hs.Harnesses {
		if d.Wraps != nil {
			wrapped = append(wrapped, d.Wraps.Origins...)
		}
		if d.Attribution.Env == "" {
			continue
		}
		if id := strings.TrimSpace(o.HarnessEnv(d.Attribution.Env)); id != "" {
			cands = append(cands, envCandidate{kind: d.Kind, name: d.Name, env: d.Attribution.Env, id: id, precedence: d.Attribution.Precedence, origin: d.Attribution.Origin, wraps: d.Wraps != nil})
		}
	}
	detected := len(cands) > 0
	cands = rankCandidates(cands, wrapped, o.HarnessEnv)
	switch len(cands) {
	case 0:
		return harnessCaller{detected: detected}, nil
	case 1:
	default:
		names := make([]string, len(cands))
		for i, c := range cands {
			names[i] = c.env
		}
		return harnessCaller{detected: true, warning: fmt.Sprintf("several harness session variables are set (%s); pass the caller explicitly", strings.Join(names, ", "))}, nil
	}
	w := cands[0]
	c, err := o.Client.ResolveConnection(ctx, w.kind, w.id)
	var apiErr *client.Error
	if errors.As(err, &apiErr) && apiErr.Status == 404 {
		return harnessCaller{detected: true, warning: fmt.Sprintf("%s is set but there is %s", w.env, apiErr.Msg),
			unconnected: &contract.Reporter{Label: w.id, Harness: w.name}}, nil
	}
	if err != nil {
		return harnessCaller{}, err
	}
	h := harnessCaller{session: &contract.SessionRef{ConnectionID: c.ID, ExternalSessionID: w.id}, source: w.env, detected: true}
	o.harnessCaller = &h
	return h, nil
}

// envCandidate is a harness whose session variable is set.
type envCandidate struct {
	kind, name, env, id string
	precedence          *harness.Precedence
	// origin: the harness may be wrapped (harness.Attribution.Origin).
	origin *harness.Origin
	// wraps: the harness runs others' sessions (harness.Wraps).
	wraps bool
}

// rankCandidates applies harness.Precedence and harness.Wraps to several
// set variables: the owning candidates if any, else those that neither
// yield nor are wrapped. A wrapped candidate drops out when a wrapper's
// variable is set or its origin variable holds an origin a wrapper leaves
// (wrapped).
func rankCandidates(cands []envCandidate, wrapped []string, getenv func(string) string) []envCandidate {
	if len(cands) < 2 {
		return cands
	}
	wrapperSet := slices.ContainsFunc(cands, func(c envCandidate) bool { return c.wraps })
	inWrapper := func(c envCandidate) bool {
		if c.origin == nil {
			return false
		}
		return wrapperSet || (c.origin.Env != "" && slices.Contains(wrapped, strings.TrimSpace(getenv(c.origin.Env))))
	}
	var owns, kept []envCandidate
	for _, c := range cands {
		switch {
		case c.precedence != nil && harness.AnyMatches(c.precedence.Owns, getenv):
			owns = append(owns, c)
		case c.precedence != nil && harness.AnyMatches(c.precedence.Yields, getenv):
		case inWrapper(c):
		default:
			kept = append(kept, c)
		}
	}
	if len(owns) > 0 {
		return owns
	}
	return kept
}

// IDArgs names one task or schedule.
type IDArgs struct {
	ID int64 `json:"id" jsonschema:"task or schedule id"`
}

// ---- context, projects, models ----

// ContextOut is get_context.
type ContextOut struct {
	Session       *contract.SessionRef `json:"session"`
	Cwd           string               `json:"cwd"`
	Project       *contract.Project    `json:"project"`
	ProjectSource string               `json:"projectSource"` // session | "" (unresolved)
	ProjectError  string               `json:"projectError,omitempty"`
	// CallerTaskID: the stage task that owns the caller's session.
	CallerTaskID            *int64  `json:"callerTaskId"`
	LaunchAttempt           int     `json:"launchAttempt,omitempty"`
	SecretRequestsAvailable bool    `json:"secretRequestsAvailable"`
	SecretRequestsReason    string  `json:"secretRequestsReason,omitempty"`
	BindingID               *int64  `json:"bindingId"`
	WorkspaceID             string  `json:"workspaceId,omitempty"`
	TreeID                  *int64  `json:"treeId"`
	TreeTitle               *string `json:"treeTitle"`
	APIURL                  string  `json:"apiUrl"`
	// SessionSource: where session came from (request, argument,
	// STAGE_CALLER_SESSION or a harness variable such as T3CODE_THREAD_ID).
	SessionSource string `json:"sessionSource,omitempty"`
	// CallerWarning: why a harness session variable named no caller.
	CallerWarning string `json:"callerWarning,omitempty"`
	// Machines says that more than one machine can run Project, and how to
	// see what each can take ("": at most one can).
	Machines string `json:"machines,omitempty"`
}

// CapacityArgs is get_capacity.
type CapacityArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title: only machines that can run it are usable, with the connectionId and workspaceId to create tasks there; omitted = every machine with its projects"`
}

// Capacity is what each machine can take now.
func (o *Ops) Capacity(ctx context.Context, a CapacityArgs) (contract.Capacity, error) {
	var project int64
	if strings.TrimSpace(a.Project) != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return contract.Capacity{}, err
		}
		project = p.ID
	}
	return o.Client.Capacity(ctx, project)
}

// Context resolves the caller's session, directory and project.
func (o *Ops) Context(ctx context.Context, a CallerArgs) (ContextOut, error) {
	c, err := o.caller(ctx, a)
	if err != nil {
		return ContextOut{}, err
	}
	out := ContextOut{Session: c.Session, Cwd: c.Cwd, APIURL: o.Client.BaseURL, SessionSource: c.Source}
	if c.Session == nil {
		h, err := o.fromHarnessEnv(ctx)
		if err != nil {
			return out, err
		}
		out.CallerWarning = h.warning
		out.ProjectError = "No caller session. Pass callerSession or specify a project on creation."
		return out, nil
	}
	d, err := o.Client.SessionContext(ctx, *c.Session)
	if err != nil {
		if client.IsStatus(err, 404) || client.IsStatus(err, 409) || client.IsStatus(err, 502) || client.IsStatus(err, 503) {
			out.ProjectError = err.Error() + ". Pass a project explicitly for backlog or choose an exact launch destination."
			return out, nil
		}
		return out, err
	}
	out.Project = d.Project
	if d.Project != nil {
		out.ProjectSource = "session"
		// An older server has no capacity: the line is left out.
		if c, err := o.Client.Capacity(ctx, d.Project.ID); err == nil {
			out.Machines = c.Discovery(o.cli())
		}
	} else {
		out.ProjectError = "No Stage project is recorded for this session. Choose a project explicitly for backlog."
	}
	if d.Task != nil {
		out.CallerTaskID = &d.Task.ID
		out.LaunchAttempt = d.Task.LaunchAttempt
		if out.LaunchAttempt > 0 {
			out.SecretRequestsAvailable, out.SecretRequestsReason = o.Client.SecretSupport(ctx, d.Task.ID, out.LaunchAttempt, c.Session)
		}
		out.BindingID = d.Task.BindingID
		out.WorkspaceID = d.Task.WorkspaceID
		if w := d.Task.Workspace; w != nil && w.Source == "pinned" && w.BindingID > 0 {
			out.BindingID = &w.BindingID
		}
		out.TreeID = d.Task.TreeID
		out.TreeTitle = d.Task.TreeTitle
	}
	return out, nil
}

// ProjectsOut is list_projects.
type ProjectsOut struct {
	Connections []contract.ConnectionSummary `json:"connections"`
	client.ProjectSummaries
}

// ListProjectsArgs is list_projects.
type ListProjectsArgs struct {
	Archived string `json:"archived,omitempty" jsonschema:"false (default: active projects) | true (archived only) | all"`
}

func (o *Ops) ListProjects(ctx context.Context, a ListProjectsArgs) (ProjectsOut, error) {
	ps, err := o.Client.ProjectSummariesArchived(ctx, a.Archived)
	if err != nil {
		return ProjectsOut{}, err
	}
	cs, err := o.Client.Connections(ctx)
	if err != nil {
		return ProjectsOut{}, err
	}
	connections := make([]contract.ConnectionSummary, 0, len(cs))
	for _, c := range cs {
		connections = append(connections, contract.SummarizeConnection(c, ""))
	}
	return ProjectsOut{ProjectSummaries: ps, Connections: connections}, nil
}

type ModelsArgs struct {
	ConnectionID int64   `json:"connectionId" jsonschema:"harness connection from list_projects"`
	WorkspaceID  *string `json:"workspaceId,omitempty" jsonschema:"exact workspace on the selected connection from list_projects"`
}
type ModelsOut struct {
	Capabilities *execution.Capabilities `json:"capabilities,omitempty"`
}

func (o *Ops) ListModels(ctx context.Context, a ModelsArgs) (ModelsOut, error) {
	if a.ConnectionID <= 0 {
		return ModelsOut{}, errors.New("connectionId is required: choose a harness connection from list_projects")
	}
	if err := validateWorkspaceSelector(a.WorkspaceID); err != nil {
		return ModelsOut{}, err
	}
	c, err := o.destinationCapabilities(ctx, a.ConnectionID, a.WorkspaceID)
	c.Actions = slices.DeleteFunc(c.Actions, func(a execution.Action) bool { return !a.Allows(execution.CallerAgent) })
	return ModelsOut{Capabilities: &c}, err
}

func validateWorkspaceSelector(workspaceID *string) error {
	if workspaceID == nil {
		return nil
	}
	if *workspaceID == "" {
		return fmt.Errorf("workspaceId is empty, %s", destinationHelp)
	}
	return nil
}

func (o *Ops) destinationCapabilities(ctx context.Context, connectionID int64, workspaceID *string) (execution.Capabilities, error) {
	if workspaceID != nil {
		return o.Client.DestinationCapabilities(ctx, connectionID, *workspaceID)
	}
	return o.Client.Capabilities(ctx, connectionID)
}

// ---- task config shared by tasks and schedules ----

// ConfigArgs is the task configuration (create_task, create_schedule).
type ConfigArgs struct {
	ConnectionID    int64        `json:"connectionId,omitempty" jsonschema:"destination connection from list_projects; required with workspaceId. Omit it to plan backlog with no harness: any agent can claim it, and Start needs a connection and workspace first"`
	WorkspaceID     *string      `json:"workspaceId,omitempty" jsonschema:"exact destination workspace on the selected connection from list_projects, including unbound workspaces"`
	ExecutionConfig *ConfigInput `json:"executionConfig,omitempty" jsonschema:"the selected connection's model, options, permission and mode from list_models; options include the harness's launch options (a worktree, its base ref or branch where the harness declares them), and an option left out takes its declared default; omitted = the connection's pinned model when the workspace offers it, else the harness defaults"`
	Project         string       `json:"project,omitempty" jsonschema:"Stage project id or unambiguous exact title; optional with workspaceId. Sets historical context and can use the caller's Stage project for backlog"`
	Title           string       `json:"title" jsonschema:"short task title"`
	Prompt          string       `json:"prompt,omitempty" jsonschema:"the full prompt the agent session starts with; self-contained. Optional: a launch with no prompt sends the title"`
	ImagePaths      []string     `json:"imagePaths,omitempty" jsonschema:"local image files (png/jpeg/gif/webp) sent with the prompt; stdio/CLI only. At most 8 images in all (attachmentIds, imagePaths, images)"`
	Images          []ImageInput `json:"images,omitempty" jsonschema:"inline images sent with the prompt (any transport); uploaded first, like imagePaths"`
	AttachmentIDs   []int64      `json:"attachmentIds,omitempty" jsonschema:"staged upload ids (POST /api/uploads) to attach, before imagePaths and images"`
}

// ImageInput is an inline image, staged through POST /api/uploads.
type ImageInput struct {
	Name     string `json:"name,omitempty" jsonschema:"file name (default image.<subtype>)"`
	MimeType string `json:"mimeType" jsonschema:"image/png | image/jpeg | image/gif | image/webp; must match the data"`
	Data     string `json:"data" jsonschema:"standard base64 of the image bytes (at most 10 MB decoded)"`
}

// decode validates the image as POST /api/uploads would.
func (in ImageInput) decode() (string, []byte, error) {
	if !slices.Contains(contract.AttachmentMimeTypes, in.MimeType) {
		return "", nil, fmt.Errorf("unsupported image mimeType %q (want %s)", in.MimeType, strings.Join(contract.AttachmentMimeTypes, ", "))
	}
	if len(in.Data) > base64.StdEncoding.EncodedLen(contract.MaxAttachmentBytes) {
		return "", nil, errors.New("image is larger than 10 MB")
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		return "", nil, fmt.Errorf("image data is not valid base64: %w", err)
	}
	if len(data) == 0 {
		return "", nil, errors.New("image is empty")
	}
	if len(data) > contract.MaxAttachmentBytes {
		return "", nil, errors.New("image is larger than 10 MB")
	}
	if got := http.DetectContentType(data); got != in.MimeType {
		return "", nil, fmt.Errorf("image data is %s, not mimeType %s", got, in.MimeType)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "image." + strings.TrimPrefix(in.MimeType, "image/")
	}
	return name, data, nil
}

// resolvedConfig is ConfigArgs resolved against the API.
type resolvedConfig struct {
	connectionID  int64
	workspaceID   string
	config        *execution.Config
	projectID     int64
	attachmentIDs []int64
}

func strPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// runBy parses stage | agent ("" = omitted).
func runBy(s string) (*contract.RunBy, error) {
	v := contract.RunBy(strings.TrimSpace(s))
	if v == "" {
		return nil, nil
	}
	if !v.Valid() {
		return nil, fmt.Errorf("invalid runBy %q (want stage|agent)", s)
	}
	return &v, nil
}

// parsedReview is a review argument: review nil = omitted (or inherit).
type parsedReview struct {
	review  *contract.Review
	inherit bool
}

// review parses optional | required | inherit ("" = omitted; ADR 0026).
func review(s string) (parsedReview, error) {
	switch v := strings.TrimSpace(s); v {
	case "":
		return parsedReview{}, nil
	case "inherit":
		return parsedReview{inherit: true}, nil
	default:
		r := contract.Review(v)
		if !r.Valid() {
			return parsedReview{}, fmt.Errorf("invalid review %q (want optional|required|inherit)", v)
		}
		return parsedReview{review: &r}, nil
	}
}

// uploadImages stages local and inline images and returns their attachment
// ids (paths first). kept counts the other images toward the limit; every
// image is checked before any upload.
func (o *Ops) uploadImages(ctx context.Context, paths []string, images []ImageInput, kept int) ([]int64, error) {
	if len(paths) == 0 && len(images) == 0 {
		return nil, nil
	}
	if kept+len(paths)+len(images) > contract.MaxTaskAttachments {
		return nil, fmt.Errorf("at most %d images", contract.MaxTaskAttachments)
	}
	if len(paths) > 0 && !o.LocalFiles {
		return nil, errors.New("imagePaths needs local file access: use images (inline base64), the stdio MCP server (`stage mcp`) or the CLI")
	}
	type upload struct {
		name string
		data []byte
	}
	inline := make([]upload, 0, len(images))
	for i, img := range images {
		name, data, err := img.decode()
		if err != nil {
			return nil, fmt.Errorf("images[%d]: %w", i, err)
		}
		inline = append(inline, upload{name, data})
	}
	ids := make([]int64, 0, len(paths)+len(images))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		att, err := o.Client.Upload(ctx, filepath.Base(p), data)
		if err != nil {
			return nil, fmt.Errorf("upload %s: %w", p, err)
		}
		ids = append(ids, att.ID)
	}
	for i, img := range inline {
		att, err := o.Client.Upload(ctx, img.name, img.data)
		if err != nil {
			return nil, fmt.Errorf("upload images[%d]: %w", i, err)
		}
		ids = append(ids, att.ID)
	}
	return ids, nil
}

func (o *Ops) resolveConfig(ctx context.Context, a ConfigArgs, c agentctx.Caller, needsDestination bool) (resolvedConfig, error) {
	rc := resolvedConfig{connectionID: a.ConnectionID}
	if err := validateWorkspaceSelector(a.WorkspaceID); err != nil {
		return rc, err
	}
	if needsDestination && a.WorkspaceID == nil {
		return rc, fmt.Errorf("launch destination required: %s", destinationHelp)
	}
	if a.WorkspaceID != nil {
		rc.workspaceID = *a.WorkspaceID
	}
	if rc.connectionID < 0 || rc.connectionID == 0 && a.WorkspaceID != nil {
		return rc, fmt.Errorf("connectionId is required with workspaceId: %s", destinationHelp)
	}
	if rc.connectionID == 0 {
		// No harness: backlog any agent can claim (ADR 0019). The caller's
		// connection is not borrowed.
		if a.ExecutionConfig != nil {
			return rc, fmt.Errorf("executionConfig needs a connectionId: %s", destinationHelp)
		}
		p, _, err := agentctx.ResolveProject(ctx, o.Client, c, a.Project)
		if err != nil {
			return rc, fmt.Errorf("%w, or %s", err, destinationHelp)
		}
		rc.projectID = p.ID
		uploaded, err := o.uploadImages(ctx, a.ImagePaths, a.Images, len(a.AttachmentIDs))
		if len(a.AttachmentIDs)+len(uploaded) > 0 {
			rc.attachmentIDs = append(slices.Clone(a.AttachmentIDs), uploaded...)
		}
		return rc, err
	}
	if a.WorkspaceID == nil || strings.TrimSpace(a.Project) != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, c, a.Project)
		if err != nil {
			return rc, fmt.Errorf("%w, or %s", err, destinationHelp)
		}
		rc.projectID = p.ID
	}
	h, err := o.harnesses(ctx)
	if err != nil {
		return rc, err
	}
	conn := h.get(rc.connectionID)
	if conn == nil {
		return rc, fmt.Errorf("connection %d is unavailable, %s", rc.connectionID, destinationHelp)
	}
	if !conn.Active {
		return rc, fmt.Errorf("connection %d was replaced, %s", rc.connectionID, destinationHelp)
	}
	// Without a model choice, a new task starts with its connection's pinned model and options, when its destination offers them.
	pin := conn.NewTaskConfig
	config := execution.Config{}
	if a.ExecutionConfig != nil {
		config, err = a.ExecutionConfig.config()
		if err != nil {
			return rc, err
		}
	}
	var caps *execution.Capabilities
	if pin != nil && config.Model == "" {
		f, err := o.destinationCapabilities(ctx, rc.connectionID, a.WorkspaceID)
		if err != nil {
			return rc, err
		}
		caps = &f
		if f.ValidateConfig(execution.Config{Model: pin.Model, Options: pin.Options}) != nil {
			pin = nil
		}
	}
	if pin != nil && config.Model == "" {
		config.Model = pin.Model
		for _, o := range pin.Options {
			if _, set := config.Lookup(o.ID); !set {
				config.Options = append(config.Options, o)
			}
		}
	}
	rc.config = &config
	images := len(a.AttachmentIDs)+len(a.ImagePaths)+len(a.Images) > 0
	if config.Model != "" || config.Mode != "" || config.Permission != "" || len(config.Options) > 0 || images {
		if caps == nil {
			f, err := o.destinationCapabilities(ctx, rc.connectionID, a.WorkspaceID)
			if err != nil {
				return rc, err
			}
			caps = &f
		}
		if err := caps.ValidateConfig(config); err != nil {
			return rc, err
		}
		if images {
			if err := execution.RequireAvailable("images", caps.Operations[execution.OpImages]); err != nil {
				return rc, err
			}
		}
	}
	uploaded, err := o.uploadImages(ctx, a.ImagePaths, a.Images, len(a.AttachmentIDs))
	if len(a.AttachmentIDs)+len(uploaded) > 0 {
		rc.attachmentIDs = append(slices.Clone(a.AttachmentIDs), uploaded...)
	}
	return rc, err
}

// ---- tasks ----

// TaskRow is a compact task for lists.
type TaskRow struct {
	ConnectionID *int64             `json:"connectionId"` // null: no harness yet
	WorkspaceID  string             `json:"workspaceId,omitempty"`
	ID           int64              `json:"id"`
	Title        string             `json:"title"`
	State        contract.TaskState `json:"state"`
	// Status is the task's one status (ADR 0031): backlog, running,
	// needs_input, paused, to_review, failed, completed or closed.
	Status            contract.TaskStatus `json:"status"`
	ProjectID         int64               `json:"projectId"`
	Project           string              `json:"project"`
	ExternalSessionID *string             `json:"externalSessionId,omitempty"`
	TreeID            *int64              `json:"treeId,omitempty"`
	Needs             []int64             `json:"needs,omitempty"`
	// Readiness: blocked | ready for a backlog tree member, ready for a
	// standalone backlog task run by agent.
	Readiness  *contract.Readiness  `json:"readiness,omitempty"`
	TreeStatus *contract.TreeStatus `json:"treeStatus,omitempty"` // its tree's status (open | completed | closed)
	TreePaused bool                 `json:"treePaused,omitempty"` // it starts only once resume_tree ran
	Archived   bool                 `json:"archived,omitempty"`
	ScheduleID *int64               `json:"scheduleId,omitempty"`
	// LastWordPreview is the session's latest assistant reply, one plain
	// line (get_task has the full finalReply).
	LastWordPreview *string   `json:"lastWordPreview,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Claimed: an open agent claim; Stale: it has had no note or report for
	// the configured stale time (ADR 0025).
	Claimed bool `json:"claimed,omitempty"`
	Stale   bool `json:"stale,omitempty"`
	// LastNote: an agent-run task's newest note since the claim, one plain
	// line (agentRun.lastNote).
	LastNote *string `json:"lastNote,omitempty"`
	// LaunchBlock: why Stage could not start it on its own, and when it
	// tries again (retryAt null: held until started manually).
	LaunchBlock *contract.LaunchBlock `json:"launchBlock,omitempty"`
	// Pause: requested, or in effect once pausedAt is set (status paused).
	Pause *contract.TaskPause `json:"pause,omitempty"`
}

func taskRow(t client.Task) TaskRow {
	var lastNote *string
	if t.AgentRun != nil && t.AgentRun.LastNote != nil {
		lastNote = &t.AgentRun.LastNote.Preview
	}
	return TaskRow{
		LastNote:     lastNote,
		LaunchBlock:  t.LaunchBlock,
		Pause:        t.Pause,
		ConnectionID: t.ConnectionID,
		WorkspaceID:  t.WorkspaceID,
		ID:           t.ID, Title: t.Title, State: t.State, Status: t.Status, ProjectID: t.ProjectID, Project: t.ProjectTitle,
		ExternalSessionID: t.ExternalSessionID, TreeID: t.TreeID, Needs: t.Needs, Readiness: t.Readiness, TreeStatus: t.TreeStatus, TreePaused: t.TreePaused,
		Archived:   t.ArchivedAt != nil,
		ScheduleID: t.ScheduleID, LastWordPreview: t.LastWordPreview,
		UpdatedAt: t.UpdatedAt,
		Claimed:   t.AgentRun != nil && t.AgentRun.Active,
		Stale:     t.AgentRun != nil && t.AgentRun.Stale,
	}
}

// ListTasksArgs is list_tasks.
type ListTasksArgs struct {
	OriginSession *contract.SessionRef `json:"originSession,omitempty"`
	Project       string               `json:"project,omitempty" jsonschema:"project id or title; omitted = all projects"`
	States        []string             `json:"states,omitempty" jsonschema:"backlog|launching|running|needs_input|done|failed|interrupted|cancelled"`
	Query         string               `json:"query,omitempty" jsonschema:"substring of title or prompt"`
	ScheduleID    *int64               `json:"scheduleId,omitempty" jsonschema:"only tasks this schedule spawned"`
	From          string               `json:"from,omitempty" jsonschema:"createdAt >= from: ISO date or RFC 3339 datetime (no zone = UTC)"`
	To            string               `json:"to,omitempty" jsonschema:"createdAt < to: ISO date or RFC 3339 datetime (no zone = UTC)"`
	CompletedFrom string               `json:"completedFrom,omitempty" jsonschema:"completedAt (user acceptance) >= completedFrom: ISO date or RFC 3339 datetime (no zone = UTC)"`
	Finished      string               `json:"finished,omitempty" jsonschema:"false (default: work left, not archived) | true (completed or closed; the default with completedFrom) | all (archived unfinished work too)"`
	Readiness     string               `json:"readiness,omitempty" jsonschema:"ready | blocked: backlog tasks with this readiness (list_ready lists only work you may take)"`
	Limit         int                  `json:"limit,omitempty" jsonschema:"max rows (default 50)"`
}

// TasksOut is list_tasks.
type TasksOut struct {
	Tasks []TaskRow `json:"tasks"`
	Total int       `json:"total"`
}

func (o *Ops) ListTasks(ctx context.Context, a ListTasksArgs) (TasksOut, error) {
	if slices.Contains(a.States, "settled") {
		return TasksOut{}, contract.Invalid("state settled was removed in API v9; use state done (completedAt marks acceptance)")
	}
	var q client.TaskQuery
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return TasksOut{}, err
		}
		q.ProjectID = &p.ID
	}
	q.States, q.Q = a.States, a.Query
	q.OriginSession = a.OriginSession
	q.ScheduleID = a.ScheduleID
	var err error
	if q.From, err = parseTime("from", a.From); err != nil {
		return TasksOut{}, err
	}
	if q.To, err = parseTime("to", a.To); err != nil {
		return TasksOut{}, err
	}
	if q.CompletedFrom, err = parseTime("completedFrom", a.CompletedFrom); err != nil {
		return TasksOut{}, err
	}
	switch a.Finished {
	case "", "false", "true", "all":
		q.Finished = a.Finished
	default:
		return TasksOut{}, fmt.Errorf("invalid finished %q (want false|true|all)", a.Finished)
	}
	switch a.Readiness {
	case "", string(contract.ReadinessReady), string(contract.ReadinessBlocked):
		q.Readiness = a.Readiness
	default:
		return TasksOut{}, fmt.Errorf("invalid readiness %q (want ready|blocked)", a.Readiness)
	}
	ts, err := o.Client.Tasks(ctx, q)
	if err != nil {
		return TasksOut{}, err
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 50
	}
	out := TasksOut{Tasks: []TaskRow{}, Total: len(ts)}
	for i, t := range ts {
		if i >= limit {
			break
		}
		out.Tasks = append(out.Tasks, taskRow(t))
	}
	return out, nil
}

// parseTime parses an ISO date (midnight UTC) or RFC 3339 datetime
// (no zone = UTC), as the REST list filters do; "" = nil.
func parseTime(name, v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return &t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("invalid %s %q (want ISO date or datetime)", name, v)
}

// GetTaskArgs is get_task.
type GetTaskArgs struct {
	ID    int64 `json:"id" jsonschema:"task id"`
	Brief bool  `json:"brief,omitempty" jsonschema:"also return brief: the pickup text for working the task yourself (prompt, accepted handoffs, and how to claim or report it from its current state, and how to reach Stage over MCP, the CLI or HTTP)"`
}

func (o *Ops) GetTask(ctx context.Context, a GetTaskArgs) (client.TaskDetail, error) {
	if a.Brief {
		return o.Client.TaskWithBrief(ctx, a.ID)
	}
	return o.Client.Task(ctx, a.ID)
}

// WaitArgs are the tree and start options of create_task.
type WaitArgs struct {
	TreeID *int64  `json:"treeId,omitempty" jsonschema:"join this tree as a parallel root unless needs are given (default: the needs' tree, else a new tree when there are needs)"`
	Needs  []int64 `json:"needs,omitempty" jsonschema:"task ids this task runs after (same tree): it starts once all of them are completed; tasks sharing a need run in parallel"`
	RunBy  string  `json:"runBy,omitempty" jsonschema:"standalone task only (a tree member follows its tree; set it there with update_tree): stage (default) | agent (an agent pulls it through claim_task and report_task)"`
}

// CreateTaskArgs is create_task.
type CreateTaskArgs struct {
	InitialNote string `json:"initialNote,omitempty"`
	ConfigArgs
	WaitArgs
	CallerArgs
	ReporterArgs
	Start       bool   `json:"start,omitempty" jsonschema:"start now (not with needs or claim); default: save to backlog"`
	Claim       bool   `json:"claim,omitempty" jsonschema:"create it and claim it for yourself in one call: Stage marks it running, launches nothing and returns the brief (the claim_task result). Not with start. To run work after your own: create and claim your task, then create the dependent with needs"`
	Exclusive   *bool  `json:"exclusive,omitempty" jsonschema:"with claim: hold the task for your session (default true); false shares the claim"`
	AutoMachine bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when the task starts, one that has the project and is not busy; connectionId and workspaceId then give its harness, model and project. Set true only when the user asks for it (default: it runs on connectionId)"`
	Review      string `json:"review,omitempty" jsonschema:"inherit (default: the tree's, optional outside a tree; omit unless the user asks) | optional (an agent's done report completes it) | required (a done report leaves it done for a person to review and complete)"`
}

func (o *Ops) CreateTask(ctx context.Context, a CreateTaskArgs) (client.Task, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return client.Task{}, err
	}
	if a.Claim {
		return client.Task{}, errors.New("claim: use CreateClaimedTask")
	}
	if a.Exclusive != nil {
		return client.Task{}, contract.Invalid("exclusive applies to a claim: send it with claim: true")
	}
	if a.Reporter != nil {
		return client.Task{}, contract.Invalid("reporter applies to a claim: send it with claim: true")
	}
	in, err := o.createTask(ctx, a, c)
	if err != nil {
		return client.Task{}, err
	}
	return o.Client.CreateTask(ctx, in)
}

// CreateClaimedTask is create_task with claim: the task is created and
// claimed for the caller in one call (ADR 0022).
func (o *Ops) CreateClaimedTask(ctx context.Context, a CreateTaskArgs) (client.TaskClaim, error) {
	if a.Start {
		return client.TaskClaim{}, contract.Invalid("a claimed task cannot also start: the caller runs it")
	}
	c, reporter, err := o.reportingCaller(ctx, a.CallerArgs, a.Reporter)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in, err := o.createTask(ctx, a, c)
	if err != nil {
		return client.TaskClaim{}, err
	}
	in.Exclusive = new(exclusive(a.Exclusive))
	in.Reporter = reporter
	return o.Client.CreateClaimedTask(ctx, in, c.Session)
}

// CreateTaskTool is the create_task tool: a claim returns the claim result
// ({task, brief, created}), otherwise the task.
func (o *Ops) CreateTaskTool(ctx context.Context, a CreateTaskArgs) (any, error) {
	if a.Claim {
		return o.CreateClaimedTask(ctx, a)
	}
	return o.CreateTask(ctx, a)
}

func (o *Ops) createTask(ctx context.Context, a CreateTaskArgs, c agentctx.Caller) (client.CreateTask, error) {
	by, err := runBy(a.RunBy)
	if err != nil {
		return client.CreateTask{}, err
	}
	rv, err := review(a.Review)
	if err != nil {
		return client.CreateTask{}, err
	}
	rc, err := o.resolveConfig(ctx, a.ConfigArgs, c, a.Start)
	if err != nil {
		return client.CreateTask{}, err
	}
	return client.CreateTask{
		ConnectionID: rc.connectionID, WorkspaceID: rc.workspaceID, ExecutionConfig: rc.config, ProjectID: rc.projectID, Title: a.Title, Prompt: a.Prompt,
		InitialNote: strPtr(a.InitialNote), AttachmentIDs: rc.attachmentIDs,
		TreeID: a.TreeID, Needs: a.Needs, RunBy: by, Review: rv.review, OriginSession: c.Session,
		Start: a.Start, AutoMachine: a.AutoMachine,
	}, nil
}

// UpdateArgs are editable config fields (nil = unchanged). Outside backlog
// only the title changes.
type UpdateArgs struct {
	ConnectionID    contract.Optional[int64]       `json:"connectionId,omitzero" jsonschema:"destination connection from list_projects; null removes the harness, its workspace and executionConfig (backlog any agent can claim; a schedule must be paused)"`
	WorkspaceID     contract.Optional[string]      `json:"workspaceId,omitzero" jsonschema:"exact destination workspace from list_projects; null clears the pin"`
	ExecutionConfig contract.Optional[ConfigInput] `json:"executionConfig,omitzero" jsonschema:"replaces the stored model, options, permission and mode (list_models); null clears it (the harness defaults)"`
	ID              int64                          `json:"id"`
	Project         *string                        `json:"project,omitempty" jsonschema:"move to project (id or title)"`
	Title           *string                        `json:"title,omitempty"`
	Prompt          *string                        `json:"prompt,omitempty"`
	// Images: the result is attachmentIds (else the current images) then
	// imagePaths then images, sent as the exact set (PATCH attachmentIds).
	AttachmentIDs *[]int64     `json:"attachmentIds,omitempty" jsonschema:"the exact images to keep: ids from the current attachments (get_task or get_schedule) or staged uploads; current images not listed are deleted; [] removes all. Omitted keeps the current images"`
	ImagePaths    []string     `json:"imagePaths,omitempty" jsonschema:"local image files added after the kept images; stdio/CLI only"`
	Images        []ImageInput `json:"images,omitempty" jsonschema:"inline images added after the kept images (any transport). At most 8 images in all"`
}

// imagePatch is the attachmentIds a's image fields send (set=false: none);
// current reads the stored images when attachmentIds is omitted.
func (o *Ops) imagePatch(ctx context.Context, a UpdateArgs, current func() ([]contract.Attachment, error)) ([]int64, bool, error) {
	if a.AttachmentIDs == nil && len(a.ImagePaths) == 0 && len(a.Images) == 0 {
		return nil, false, nil
	}
	ids := []int64{}
	if a.AttachmentIDs != nil {
		ids = append(ids, *a.AttachmentIDs...)
	} else {
		atts, err := current()
		if err != nil {
			return nil, false, err
		}
		for _, att := range atts {
			ids = append(ids, att.ID)
		}
	}
	added, err := o.uploadImages(ctx, a.ImagePaths, a.Images, len(ids))
	return append(ids, added...), true, err
}

func (o *Ops) configPatch(ctx context.Context, a UpdateArgs, current func() ([]contract.Attachment, error)) (client.Patch, error) {
	p := client.Patch{}
	if a.ConnectionID.Set {
		p["connectionId"] = a.ConnectionID.Ptr()
	}
	if a.WorkspaceID.Set {
		p["workspaceId"] = a.WorkspaceID.Ptr()
	} else if a.ConnectionID.Null {
		p["workspaceId"] = nil
	}
	if a.Project != nil {
		pr, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, *a.Project)
		if err != nil {
			return nil, err
		}
		p["projectId"] = pr.ID
	}
	if a.ExecutionConfig.Null {
		p["executionConfig"] = nil
	} else if a.ExecutionConfig.Set {
		cfg, err := a.ExecutionConfig.V.config()
		if err != nil {
			return nil, err
		}
		// The API validates against the destination resolved for this edit.
		p["executionConfig"] = cfg
	}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.Prompt != nil {
		p["prompt"] = *a.Prompt
	}
	ids, set, err := o.imagePatch(ctx, a, current)
	if err != nil {
		return nil, err
	}
	if set {
		p["attachmentIds"] = ids
	}
	return p, nil
}

// UpdateTaskArgs is update_task.
type UpdateTaskArgs struct {
	UpdateArgs
	AutoMachine *bool   `json:"autoMachine,omitempty" jsonschema:"true: Stage picks the machine when it starts, one that has the project and is not busy (only when the user asks for it); false pins it to its connection. Setting connectionId without this pins it there. Backlog only"`
	RunBy       *string `json:"runBy,omitempty" jsonschema:"stage | agent; standalone backlog task only (a tree member follows its tree: update_tree)"`
	Review      *string `json:"review,omitempty" jsonschema:"optional (an agent's done report completes it) | required (it stays done for a person to review) | inherit (the tree's); any state, tree member included"`
}

func (o *Ops) UpdateTask(ctx context.Context, a UpdateTaskArgs) (client.Task, error) {
	p, err := o.configPatch(ctx, a.UpdateArgs, func() ([]contract.Attachment, error) {
		t, err := o.Client.Task(ctx, a.ID)
		return t.Attachments, err
	})
	if err != nil {
		return client.Task{}, err
	}
	if a.AutoMachine != nil {
		p["autoMachine"] = *a.AutoMachine
	}
	if a.RunBy != nil {
		by, err := runBy(*a.RunBy)
		if err != nil {
			return client.Task{}, err
		}
		if by == nil {
			return client.Task{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	if a.Review != nil {
		rv, err := review(*a.Review)
		if err != nil {
			return client.Task{}, err
		}
		if rv.inherit || rv.review == nil {
			p["review"] = nil
		} else {
			p["review"] = *rv.review
		}
	}
	return o.Client.UpdateTask(ctx, a.ID, p)
}

// DeletedOut confirms a delete.
type DeletedOut struct {
	Deleted bool  `json:"deleted"`
	ID      int64 `json:"id"`
}

func (o *Ops) DeleteTask(ctx context.Context, a IDArgs) (DeletedOut, error) {
	err := o.Client.DeleteTask(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}

// ArchiveTaskArgs is archive_task.
type ArchiveTaskArgs struct {
	ID       int64 `json:"id" jsonschema:"task id (standalone; archive a tree member's tree instead)"`
	Archived *bool `json:"archived,omitempty" jsonschema:"true (default) archives; false unarchives"`
}

func (o *Ops) ArchiveTask(ctx context.Context, a ArchiveTaskArgs) (client.Task, error) {
	return o.Client.ArchiveTask(ctx, a.ID, a.Archived == nil || *a.Archived)
}

// CloseTaskArgs is close_task (ADR 0031).
type CloseTaskArgs struct {
	ID        int64  `json:"id" jsonschema:"task id"`
	Reason    string `json:"reason" jsonschema:"required: why the work will not be done (up to 16 KiB)"`
	RequestID string `json:"requestId,omitempty" jsonschema:"idempotency key"`
}

func (o *Ops) CloseTask(ctx context.Context, a CloseTaskArgs) (client.TaskClose, error) {
	return o.Client.CloseTask(ctx, a.ID, contract.CloseRequest{RequestID: a.RequestID, Reason: a.Reason})
}

func (o *Ops) StartTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StartTask(ctx, a.ID)
}

func (o *Ops) StopTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.StopTask(ctx, a.ID)
}

// PauseTaskArgs is pause_task.
type PauseTaskArgs struct {
	ID   int64              `json:"id" jsonschema:"task id"`
	When contract.PauseWhen `json:"when,omitempty" jsonschema:"turn (default): once the agent's current turn ends | now: interrupt it"`
}

func (o *Ops) PauseTask(ctx context.Context, a PauseTaskArgs) (client.Task, error) {
	if a.When == "" {
		a.When = contract.PauseTurn
	}
	return o.Client.PauseTask(ctx, a.ID, a.When)
}

func (o *Ops) ResumeTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.ResumeTask(ctx, a.ID)
}

func (o *Ops) DuplicateTask(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.DuplicateTask(ctx, a.ID)
}

// WaitTaskArgs is wait_task.
type WaitTaskArgs struct {
	ID             int64    `json:"id"`
	Until          []string `json:"until,omitempty" jsonschema:"states to wait for (default: needs_input done failed interrupted cancelled; with question or messageAfter: done failed interrupted cancelled)"`
	TimeoutSeconds int      `json:"timeoutSeconds,omitempty" jsonschema:"give up after this many seconds (default 600, max 3600)"`
	Question       int64    `json:"question,omitempty" jsonschema:"agent-run task: also return once this question (report_task needs_input's question.id) is answered or withdrawn"`
	MessageAfter   *int64   `json:"messageAfter,omitempty" jsonschema:"agent-run task: also return once the user leaves a message (a note) newer than this journal entry id (0: any message under the claim)"`
}

// WaitOut is wait_task.
type WaitOut struct {
	Task     client.Task `json:"task"`
	Reached  bool        `json:"reached"`
	TimedOut bool        `json:"timedOut"`
	// Question: the waited-for question as last read (answer set once answered).
	Question *contract.AgentQuestion `json:"question,omitempty"`
	// Messages: the user's messages newer than messageAfter, oldest first.
	Messages []contract.AgentMessage `json:"messages,omitempty"`
}

var (
	defaultUntil = []string{"needs_input", "done", "failed", "interrupted", "cancelled"}
	// inboxUntil: waiting on an answer or a message, needs_input is the
	// question itself; return on it only when the task ends.
	inboxUntil = []string{"done", "failed", "interrupted", "cancelled"}
)

// inboxReached reports whether d's inbox has what a wait asks for, with
// the waited-for question and the newer messages.
func (a WaitTaskArgs) inboxReached(d client.TaskDetail) (bool, *contract.AgentQuestion, []contract.AgentMessage) {
	if d.AgentInbox == nil {
		// No claim any more (released, or a new launch): nothing will come.
		return true, nil, nil
	}
	reached := false
	var question *contract.AgentQuestion
	for i := range d.AgentInbox.Questions {
		if q := d.AgentInbox.Questions[i]; q.ID == a.Question {
			question = &q
			reached = !q.Pending()
		}
	}
	var messages []contract.AgentMessage
	if a.MessageAfter != nil {
		for _, m := range d.AgentInbox.Messages {
			if m.ID > *a.MessageAfter {
				messages = append(messages, m)
			}
		}
		reached = reached || len(messages) > 0
	}
	return reached, question, messages
}

func (o *Ops) WaitTask(ctx context.Context, a WaitTaskArgs) (WaitOut, error) {
	inbox := a.Question != 0 || a.MessageAfter != nil
	until := a.Until
	if len(until) == 0 {
		until = defaultUntil
		if inbox {
			until = inboxUntil
		}
	}
	if slices.Contains(until, "settled") {
		return WaitOut{}, contract.Invalid("until: settled was removed in API v9; wait for done")
	}
	for _, state := range until {
		if !contract.TaskState(state).Valid() {
			want := make([]string, len(contract.TaskStates))
			for i, s := range contract.TaskStates {
				want[i] = string(s)
			}
			return WaitOut{}, contract.Invalid("until: invalid state %q (want one of %s)", state, strings.Join(want, ", "))
		}
	}
	timeout := time.Duration(a.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	timeout = min(timeout, time.Hour)
	every := o.PollEvery
	if every <= 0 {
		every = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		d, err := o.Client.Task(ctx, a.ID)
		if err != nil {
			return WaitOut{}, err
		}
		got, question, messages := false, (*contract.AgentQuestion)(nil), []contract.AgentMessage(nil)
		if inbox {
			got, question, messages = a.inboxReached(d)
		}
		if a.Question != 0 && question == nil && d.AgentInbox != nil {
			return WaitOut{}, contract.Invalid("question %d is not under task %d's agent claim", a.Question, a.ID)
		}
		out := WaitOut{Task: d.Task, Question: question, Messages: messages}
		if got || slices.Contains(until, string(d.State)) {
			out.Reached = true
			return out, nil
		}
		if !time.Now().Before(deadline) {
			out.TimedOut = true
			return out, nil
		}
		select {
		case <-ctx.Done():
			out.TimedOut = true
			return out, ctx.Err()
		case <-time.After(min(every, time.Until(deadline))):
		}
	}
}

// ---- schedules ----

// ProjectArgs optionally names a project.
type ProjectArgs struct {
	Project string `json:"project,omitempty" jsonschema:"project id or title; omitted = all projects"`
}

// SchedulesOut is list_schedules.
type SchedulesOut struct {
	Schedules []contract.Schedule `json:"schedules"`
}

// ListSchedulesArgs is list_schedules.
type ListSchedulesArgs struct {
	ProjectArgs
	DueWithin string `json:"dueWithin,omitempty" jsonschema:"Go duration, e.g. 24h: only unpaused schedules whose next run is within it"`
}

func (o *Ops) ListSchedules(ctx context.Context, a ListSchedulesArgs) (SchedulesOut, error) {
	var pid *int64
	if a.Project != "" {
		p, _, err := agentctx.ResolveProject(ctx, o.Client, agentctx.Caller{}, a.Project)
		if err != nil {
			return SchedulesOut{}, err
		}
		pid = &p.ID
	}
	ss, err := o.Client.Schedules(ctx, pid, a.DueWithin)
	return SchedulesOut{Schedules: ss}, err
}

func (o *Ops) GetSchedule(ctx context.Context, a IDArgs) (client.ScheduleDetail, error) {
	return o.Client.Schedule(ctx, a.ID)
}

// CreateScheduleArgs is create_schedule.
type CreateScheduleArgs struct {
	Notes string `json:"notes,omitempty"`
	ConfigArgs
	CallerArgs
	Cron   string `json:"cron" jsonschema:"5-field cron (minute hour day-of-month month day-of-week) or @hourly|@daily|@weekly|@monthly"`
	Tz     string `json:"tz" jsonschema:"IANA zone the cron is evaluated in, e.g. America/New_York"`
	Paused bool   `json:"paused,omitempty"`
	RunBy  string `json:"runBy,omitempty" jsonschema:"stage (default: each fire spawns and launches a task on connectionId and workspaceId) | agent (each fire spawns a task run by agent for an agent to claim and report; no connection needed)"`
}

func (o *Ops) CreateSchedule(ctx context.Context, a CreateScheduleArgs) (contract.Schedule, error) {
	c, err := o.caller(ctx, a.CallerArgs)
	if err != nil {
		return contract.Schedule{}, err
	}
	by, err := runBy(a.RunBy)
	if err != nil {
		return contract.Schedule{}, err
	}
	// A schedule names a connection and workspace, or neither: run by agent,
	// or paused while run by Stage.
	agent := by != nil && *by == contract.RunByAgent
	rc, err := o.resolveConfig(ctx, a.ConfigArgs, c, !a.Paused && !agent || a.ConnectionID != 0)
	if err != nil {
		return contract.Schedule{}, err
	}
	return o.Client.CreateSchedule(ctx, client.CreateSchedule{
		ConnectionID: rc.connectionID, WorkspaceID: rc.workspaceID, ExecutionConfig: rc.config, ProjectID: rc.projectID, Title: a.Title, Prompt: a.Prompt,
		Notes: strPtr(a.Notes), AttachmentIDs: rc.attachmentIDs, OriginSession: c.Session,
		Cron: a.Cron, Tz: a.Tz, Paused: a.Paused, RunBy: by,
	})
}

// UpdateScheduleArgs is update_schedule.
type UpdateScheduleArgs struct {
	Notes *string `json:"notes,omitempty"`
	UpdateArgs
	Cron   *string `json:"cron,omitempty"`
	Tz     *string `json:"tz,omitempty"`
	Paused *bool   `json:"paused,omitempty" jsonschema:"true pauses, false resumes"`
	RunBy  *string `json:"runBy,omitempty" jsonschema:"stage | agent; spawned tasks keep theirs. Switching to stage needs a connection and workspace, or paused: true"`
}

func (o *Ops) UpdateSchedule(ctx context.Context, a UpdateScheduleArgs) (contract.Schedule, error) {
	p, err := o.configPatch(ctx, a.UpdateArgs, func() ([]contract.Attachment, error) {
		sc, err := o.Client.Schedule(ctx, a.ID)
		return sc.Attachments, err
	})
	if err != nil {
		return contract.Schedule{}, err
	}
	if a.Notes != nil {
		p["notes"] = *a.Notes
	}
	if a.Cron != nil {
		p["cron"] = *a.Cron
	}
	if a.Tz != nil {
		p["tz"] = *a.Tz
	}
	if a.Paused != nil {
		p["paused"] = *a.Paused
	}
	if a.RunBy != nil {
		by, err := runBy(*a.RunBy)
		if err != nil {
			return contract.Schedule{}, err
		}
		if by == nil {
			return contract.Schedule{}, errors.New("runBy must be stage or agent")
		}
		p["runBy"] = *by
	}
	return o.Client.UpdateSchedule(ctx, a.ID, p)
}

func (o *Ops) DeleteSchedule(ctx context.Context, a IDArgs) (DeletedOut, error) {
	err := o.Client.DeleteSchedule(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}

func (o *Ops) RunSchedule(ctx context.Context, a IDArgs) (client.Task, error) {
	return o.Client.RunSchedule(ctx, a.ID)
}

// PreviewArgs is preview_schedule.
type PreviewArgs struct {
	Cron string `json:"cron"`
	Tz   string `json:"tz"`
}

// PreviewOut is preview_schedule.
type PreviewOut struct {
	Next []time.Time `json:"next"`
}

func (o *Ops) PreviewSchedule(ctx context.Context, a PreviewArgs) (PreviewOut, error) {
	next, err := o.Client.PreviewSchedule(ctx, a.Cron, a.Tz)
	return PreviewOut{Next: next}, err
}

// ---- sessions ----

// RefArgs accepts one pasted reference or a connection-scoped session.
type RefArgs struct {
	Session *contract.SessionRef `json:"session,omitempty" jsonschema:"explicit scoped session instead of ref"`
	Ref     string               `json:"ref,omitempty" jsonschema:"what the user pasted: a stage task, tree, schedule, note, project, journal entry or session link (any host; markdown link ok), a harness session link, #<task id> or a session id with connectionId in session"`
}

// RefOut is read_ref: the task, tree, schedule, note, project, journal entry and/or
// session a reference names. A task reference includes its session (once
// launched); a session reference includes the task that owns it (if any); a
// tree, schedule, note, project or journal reference carries only what it names.
type RefOut struct {
	SessionRef   *contract.SessionRef   `json:"sessionRef,omitempty"`
	Links        execution.Links        `json:"links"`
	SessionTitle string                 `json:"sessionTitle,omitempty"`
	Kind         string                 `json:"kind"` // task | tree | schedule | note | project | journal | session
	Task         *client.TaskDetail     `json:"task"`
	Attempt      *int                   `json:"attempt,omitempty"`
	Tree         *client.TreeDetail     `json:"tree,omitempty"`
	Schedule     *client.ScheduleDetail `json:"schedule,omitempty"`
	Note         *contract.Note         `json:"note,omitempty"`
	Project      *contract.Project      `json:"project,omitempty"`
	Entry        *contract.JournalEntry `json:"entry,omitempty"`
	Session      *client.SessionContext `json:"session"`
	// Next: how to read the full conversation.
	Next string `json:"next,omitempty"`
}

// ReadRef resolves a pasted reference and reads what it names.
func (o *Ops) ReadRef(ctx context.Context, a RefArgs) (RefOut, error) {
	if a.Session != nil {
		if a.Ref != "" || a.Session.ConnectionID <= 0 || strings.TrimSpace(a.Session.ExternalSessionID) == "" {
			return RefOut{}, errors.New("pass a reference or a session with connectionId and externalSessionId")
		}
		a.Ref = fmt.Sprintf("/connections/%d/sessions/%s", a.Session.ConnectionID, url.PathEscape(a.Session.ExternalSessionID))
	}
	r, err := o.Client.ResolveRef(ctx, a.Ref)
	if err != nil {
		return RefOut{}, err
	}
	out := RefOut{Kind: r.Kind, SessionRef: r.Session, SessionTitle: r.SessionTitle, Links: r.Links, Attempt: r.Attempt}
	switch {
	case r.EntryID != nil:
		e, err := o.Client.GetJournalEntry(ctx, *r.EntryID)
		if err != nil {
			return out, err
		}
		out.Entry = &e
		return out, nil
	case r.ScheduleID != nil:
		sc, err := o.Client.Schedule(ctx, *r.ScheduleID)
		if err != nil {
			return out, err
		}
		out.Schedule = &sc
		return out, nil
	case r.NoteID != nil:
		n, err := o.Client.Note(ctx, *r.NoteID)
		if err != nil {
			return out, err
		}
		out.Note = &n
		return out, nil
	case r.ProjectID != nil:
		p, err := o.Client.Project(ctx, *r.ProjectID)
		if err != nil {
			return out, err
		}
		out.Project = &p
		return out, nil
	}
	if r.TreeID != nil {
		t, err := o.Client.Tree(ctx, *r.TreeID)
		if err != nil {
			return out, err
		}
		out.Tree = &t
		out.Next = fmt.Sprintf("Edit tree %d with create_task or add_to_tree (treeId %d), update_tree or start_tree (id %d), set_needs or remove_from_tree.", t.ID, t.ID, t.ID)
		return out, nil
	}
	if r.TaskID != nil {
		t, err := o.Client.Task(ctx, *r.TaskID)
		if err != nil {
			return out, err
		}
		out.Task = &t
		if r.Attempt == nil {
			out.Links = t.Links
		}
	}
	if r.Session == nil {
		out.Next = "Not launched yet: no session or conversation."
		return out, nil
	}
	if out.Task == nil {
		d, err := o.Client.SessionContext(ctx, *r.Session)
		if err != nil {
			return out, err
		}
		out.Session = &d
	}
	out.Next = "Open the session in its native harness."
	return out, nil
}
