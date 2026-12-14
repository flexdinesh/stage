// Package coordinator coordinates Stage-owned execution and recovery.
package coordinator

import (
	"context"
	"errors"
	"github.com/flexdinesh/stage/server/internal/rollout"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

type Service struct {
	store      *db.Store
	conns      *machine.Connections
	workspaces Workspaces
	log        *slog.Logger
	teams      rollout.Teams
	locks      sync.Map
	renames    renamer

	PublicURL            string // STAGE_PUBLIC_URL, named in launch journal instructions when set
	SharedAccess         bool   // Shared launch guidance requires an authorized agent transport.
	LocalAgentURL        string // owner-private endpoint for launches on the main machine
	CLI                  string // installed CLI name (install.CLIName), named in launch journal instructions
	LaunchAttemptTimeout time.Duration
	// ClaimStaleAfter: an open agent claim with no note or report for this
	// long reads stale (STAGE_CLAIM_STALE_AFTER; 0 = never, ADR 0025).
	ClaimStaleAfter time.Duration
	// StartAccess evaluates an account's destination use for start
	// authorization (auth.Service.StartAccess, Teams v1 only, #898). A
	// Teams server without one refuses every start (fail closed).
	StartAccess          db.StartAccess
	OnTransition         func(context.Context, workevent.TaskChange)
	OnObservedTransition func(context.Context, workevent.TaskChange) // observation inbox writes have already committed
	OnAccepted           func()                                      // a completion was inferred (tree release may follow)
	OnInferred           func(context.Context, int64)                // the task's completion was inferred (notifies completed)
	OnFollowup           func(context.Context, workevent.TaskChange) // a completed task's session needs input again (notifies only; ADR 0030)
}

type Workspaces interface {
	RefreshInventory(context.Context, int64) ([]execution.WorkspaceInfo, int, error)
}

type Options struct {
	Store       *db.Store
	Connections *machine.Connections
	Workspaces  Workspaces
	Log         *slog.Logger
	// Teams is the server's Teams v1 selection (zero: legacy): dependents'
	// handoffs carry a projected result, without session content.
	Teams rollout.Teams
}

// New coordinates execution across hosted harness connections.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{
		store: o.Store, conns: o.Connections, workspaces: o.Workspaces,
		log: o.Log, teams: o.Teams, LaunchAttemptTimeout: 40 * time.Second,
	}
}

func (s *Service) lock(id int64) func() {
	value, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}
func (s *Service) RecoverLaunching(ctx context.Context) {
	if err := s.store.RecoverAttempts(ctx); err != nil {
		s.log.Error("recover attempts", "err", err)
	}
}
func (s *Service) transition(ctx context.Context, t db.Transition) (db.TransitionResult, error) {
	r, e := s.store.TransitionTask(ctx, t)
	s.transitioned(ctx, t, r, e)
	return r, e
}

// claim is transition for a launch claim, authorizing the start (#898).
func (s *Service) claim(ctx context.Context, t db.Transition) (db.TransitionResult, error) {
	r, e := s.store.ClaimLaunch(ctx, t, s.StartAccess, s.authorizing())
	s.transitioned(ctx, t, r, e)
	return r, e
}

func (s *Service) transitioned(ctx context.Context, t db.Transition, r db.TransitionResult, e error) {
	if e == nil && r.Changed && s.OnTransition != nil {
		s.OnTransition(ctx, workevent.TaskChange{TaskID: t.TaskID, From: r.From, To: t.To, Detail: t.Detail, Attribution: r.Attribution})
	}
}

// authorizing: this server authorizes starts at their destination (Teams
// v1, #898). Legacy servers check and record nothing.
func (s *Service) authorizing() bool { return s.teams.Enabled() || s.StartAccess != nil }
func harnessErr(err error) error {
	if err == nil {
		return nil
	}
	var refused *execution.Refused
	if errors.As(err, &refused) {
		return &db.ConflictError{Code: "session_refused", Msg: refused.Reason}
	}
	var busy *execution.Busy
	if errors.As(err, &busy) {
		return &db.ConflictError{Code: "session_busy", Msg: busy.Reason}
	}
	return &db.HarnessError{Err: err}
}

// httpAPI names the HTTP API for a session on connection's machine: the
// public URL locally, the worker's agent gateway on a remote machine.
func (s *Service) httpAPI(connection int64) string {
	return s.httpAPIOn(s.store.ConnectionMachine(connection))
}

// httpAPIOn names the HTTP API for an agent on machine id (0: unknown,
// the server's).
func (s *Service) httpAPIOn(id int64) string {
	remote, gateways := s.conns.Machines().AgentGateways(id)
	if s.SharedAccess {
		hint := "the Stage server's HTTP API with a configured agent credential"
		if remote {
			hint = "the HTTP API through this machine's private Stage worker socket (the CLI and stdio MCP find the worker's default socket)"
		} else if p, ok := strings.CutPrefix(s.LocalAgentURL, "unix://"); ok {
			hint = agentSocketHint(s.LocalAgentURL, p, s.cliOn(id))
		}
		if s.teams.Enabled() {
			hint += teamsAgentHint(s.cliOn(id))
		}
		return hint
	}
	return httpAPI(s.PublicURL, remote, gateways)
}

// cliOn is the Stage CLI's name on machine id (0: unknown) that agent
// instructions there name: what its worker reported, else the server's
// (ADR 0028).
func (s *Service) cliOn(id int64) string {
	if n := s.conns.Machines().AgentCLI(id); n != "" {
		return n
	}
	return s.cli()
}

// requestMachine is the machine a request came from: its forwarding
// machine through a worker's agent gateway, else 0 (the server's).
func requestMachine(ctx context.Context) int64 {
	if id := db.ActingMachine(ctx); id != nil {
		return *id
	}
	return 0
}

func agentSocketHint(url, path, cli string) string {
	if cli == "" {
		cli = "stage"
	}
	return "the HTTP API on the private Stage agent socket (curl --unix-socket " + shellQuote(path) + " http://stage/api/...). " +
		"Select this installation for CLI or stdio MCP with STAGE_AGENT_URL=" + shellQuote(url) +
		" or run " + cli + " context --url " + shellQuote(url)
}

// teamsAgentHint is the Teams v1 note on agent identity (#902): a private
// socket alone acts as its machine in the machine's team (Team work only);
// acting as a person (private work, starts, their sessions) takes that
// person's team-bound agent credential, which Stage never puts in a prompt.
func teamsAgentHint(cli string) string {
	if cli == "" {
		cli = "stage"
	}
	return ". Without an agent credential the socket acts for this machine's team only (Team work, no starts or private work). " +
		"To act as a person there, that person runs " + cli + " auth agent rotate --team TEAM_ID --target ADDRESS --out FILE and sets STAGE_AGENT_CREDENTIAL_FILE=FILE for the agent; never paste the credential into a prompt"
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// attribution is kind's caller attribution (zero when unknown).
func (s *Service) attribution(kind string) harness.Attribution {
	d, _ := s.conns.Descriptor(kind)
	return d.Attribution
}
