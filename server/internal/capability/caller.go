package capability

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// API is what an operation runs against: the REST client and the session it
// calls for.
type API struct {
	Client *client.Client
	// Caller is the process's own caller context: the CLI's
	// STAGE_CALLER_SESSION and working directory. Empty for MCP servers.
	Caller agentctx.Caller
	// HarnessEnv reads this process's environment for the harness session
	// variable (harness.Attribution.Env, e.g. T3CODE_THREAD_ID): the
	// weakest caller source, for the CLI and stdio MCP (an agent's own
	// child process). Nil disables it (HTTP /mcp).
	HarnessEnv func(string) string
	// LocalFiles allows imagePaths (reads files on this host). False for
	// HTTP /mcp: the server cannot read the agent's files.
	LocalFiles bool

	harnessMu     sync.Mutex
	harnessCaller *HarnessCaller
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
func (api *API) CallerSession(ctx context.Context) (*contract.SessionRef, error) {
	c, _, err := api.ResolveCaller(ctx, CallerArgs{})
	return c.Session, err
}

// ResolveCaller is the caller and, when the harness session variable
// decided it (or failed to), what that variable told.
func (api *API) ResolveCaller(ctx context.Context, a CallerArgs) (agentctx.Caller, HarnessCaller, error) {
	claim, _ := ctx.Value(claimKey{}).(*contract.SessionRef)
	c, err := api.Caller.Resolve(a.CallerSession, a.Cwd, claim)
	if err != nil || c.Session != nil {
		return c, HarnessCaller{}, err
	}
	h, err := api.fromHarnessEnv(ctx)
	if err != nil {
		return c, h, err
	}
	if h.Session != nil {
		c.Session, c.Source = h.Session, h.Source
	}
	return c, h, nil
}

// ActionCaller is the caller a request names, and whether it is an agent: a
// harness session variable counts even when it resolves no session.
func (api *API) ActionCaller(ctx context.Context, a CallerArgs) (client.ActionCaller, error) {
	c, h, err := api.ResolveCaller(ctx, a)
	return client.ActionCaller{Session: c.Session, Agent: c.Session != nil || h.Detected}, err
}

// HarnessCaller is the caller derived from a harness's session variable,
// or why none was (Warning).
type HarnessCaller struct {
	Session *contract.SessionRef
	Source  string
	Warning string
	// Detected: a harness's session variable is set.
	Detected bool
	// Unconnected: the winning variable's harness has no connection on
	// this machine, or one to another instance that lacks the session; its
	// name and the session id stand in as the reporter.
	Unconnected *contract.Reporter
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
func (api *API) fromHarnessEnv(ctx context.Context) (HarnessCaller, error) {
	if api.HarnessEnv == nil {
		return HarnessCaller{}, nil
	}
	api.harnessMu.Lock()
	defer api.harnessMu.Unlock()
	if api.harnessCaller != nil {
		return *api.harnessCaller, nil
	}
	hs, err := api.Client.Harnesses(ctx)
	if client.IsStatus(err, http.StatusNotFound) || client.IsStatus(err, http.StatusForbidden) {
		// Shared server (#902): the server's machine is not this caller's
		// to manage (a member's agent without access to it, or a bare
		// socket's machine agent). Nothing on it can name the caller;
		// callerSession, STAGE_CALLER_SESSION and reporters still work.
		h := HarnessCaller{}
		api.harnessCaller = &h
		return h, nil
	}
	if err != nil {
		return HarnessCaller{}, err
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
		if id := strings.TrimSpace(api.HarnessEnv(d.Attribution.Env)); id != "" {
			cands = append(cands, envCandidate{kind: d.Kind, name: d.Name, env: d.Attribution.Env, id: id, precedence: d.Attribution.Precedence, origin: d.Attribution.Origin, wraps: d.Wraps != nil})
		}
	}
	detected := len(cands) > 0
	cands = rankCandidates(cands, wrapped, api.HarnessEnv)
	switch len(cands) {
	case 0:
		return HarnessCaller{Detected: detected}, nil
	case 1:
	default:
		names := make([]string, len(cands))
		for i, c := range cands {
			names[i] = c.env
		}
		return HarnessCaller{Detected: true, Warning: fmt.Sprintf("several harness session variables are set (%s); pass the caller explicitly", strings.Join(names, ", "))}, nil
	}
	w := cands[0]
	c, err := api.Client.ResolveConnection(ctx, w.kind, w.id)
	var apiErr *client.Error
	if errors.As(err, &apiErr) && apiErr.Status == 404 {
		return HarnessCaller{Detected: true, Warning: fmt.Sprintf("%s is set but there is %s", w.env, apiErr.Msg),
			Unconnected: &contract.Reporter{Label: w.id, Harness: w.name}}, nil
	}
	if err != nil {
		return HarnessCaller{}, err
	}
	h := HarnessCaller{Session: &contract.SessionRef{ConnectionID: c.ID, ExternalSessionID: w.id}, Source: w.env, Detected: true}
	api.harnessCaller = &h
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
