// Package secretuse coordinates a single approved use of private input.
// Bind is the isolation proof. Service implements the trusted-host API (ADR 0046).
package secretuse

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

var (
	ErrUnavailable = errors.New("secret use unavailable")
	ErrInvalid     = errors.New("invalid secret request")
	ErrConflict    = errors.New("secret request changed or already decided")
	ErrBusy        = errors.New("secret request limit reached")
)

// Scope comes from the trusted launcher, never from the request. Sandbox
// identifies an immutable execution environment, including its inputs.
type Scope struct {
	Installation, Registration, Sandbox string
	ExecutionID                         string
	ProjectID, TaskID                   int64
	Attempt                             int
	Owner                               db.AttemptIdentity
	Session                             execution.SessionRef
}

// Command is an argv vector, never interpreted by a shell.
type Command struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Dir        string   `json:"dir"`
}

type State string

const (
	Pending   State = "pending_input"
	Ready     State = "ready"
	Approval  State = "pending_approval"
	Running   State = "running"
	Denied    State = "denied"
	Expired   State = "expired"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Unknown   State = "unknown"
)

// Target is a trusted adapter bound to one sandbox. Accepts is a fast,
// side-effect-free preflight. Run must recheck containment before reading
// stdin, honor cancellation, discard output and retain no reader or bytes.
type Target interface {
	SandboxID() string
	Accepts(Command) bool
	Run(context.Context, Command, io.Reader) State
}

// Receipt is the entire agent-visible result. Ref is a lookup key only.
type Receipt struct {
	Ref     string
	State   State
	Expires time.Time
}

// Review goes only to the independently authenticated owner. The decision
// names this exact snapshot. It cannot authorize a later command.
type Review struct {
	Scope                 Scope
	Receipt               Receipt
	Key, Reason, Decision string
	Command               *Command
}

// Agent and Owner are separate in-process capabilities. Neither endpoint
// accepts a session identifier. Do not expose the owner over an agent channel.
type Agent struct{ run *binding }
type Owner struct{ run *binding }

type binding struct {
	ctx      context.Context
	current  func() bool
	revoke   context.CancelFunc
	scope    Scope
	target   Target
	mu       sync.Mutex
	requests map[string]*request
	active   *request
}

type request struct {
	Receipt
	key, reason, decision string
	saved                 selection
	command               *Command
	deferred              bool
	line                  []byte
	timer                 *time.Timer
}

const (
	lifetime    = 10 * time.Minute
	maxRequests = 32
)

// Bind must be called by the trusted launcher once per run, after channel
// verification. Cancel ctx on any change of identity or execution boundary.
func Bind(ctx context.Context, scope Scope, target Target) (Agent, Owner, error) {
	return bindRun(ctx, scope, target, nil)
}

func (s Scope) eligible(target Target) bool {
	return target != nil && s.Installation != "" && s.Registration != "" &&
		s.Sandbox != "" && target.SandboxID() == s.Sandbox &&
		s.ProjectID > 0 && s.TaskID > 0 && s.Attempt > 0 &&
		s.Owner.TeamID > 0 && s.Owner.InitiatorUserID > 0 && s.Owner.Kind == db.InitiatorUser &&
		s.Session.ConnectionID > 0
}

func bindRun(ctx context.Context, scope Scope, target Target, current func() bool) (Agent, Owner, error) {
	if ctx.Err() != nil || !scope.eligible(target) || scope.Session.ExternalSessionID == "" {
		return Agent{}, Owner{}, ErrUnavailable
	}
	ctx, revoke := context.WithCancel(ctx)
	b := &binding{ctx: ctx, current: current, revoke: revoke, scope: scope, target: target, requests: make(map[string]*request)}
	context.AfterFunc(ctx, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.expire()
	})
	return Agent{b}, Owner{b}, nil
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func visible(s string) bool {
	return utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func validCommand(c Command) bool {
	if !path.IsAbs(c.Executable) || !path.IsAbs(c.Dir) || len(c.Args) > 64 {
		return false
	}
	remaining := 8192
	for _, s := range append([]string{c.Executable, c.Dir}, c.Args...) {
		remaining -= len(s)
		if remaining < 0 || !visible(s) {
			return false
		}
	}
	return true
}

func (b *binding) accepts(c Command) bool {
	return validCommand(c) && b.target.SandboxID() == b.scope.Sandbox && b.target.Accepts(*clone(&c))
}

func clone(c *Command) *Command {
	if c == nil {
		return nil
	}
	return &Command{Executable: c.Executable, Dir: c.Dir, Args: slices.Clone(c.Args)}
}

func same(a, b *Command) bool {
	return a == b || a != nil && b != nil && a.Executable == b.Executable && a.Dir == b.Dir && slices.Equal(a.Args, b.Args)
}

// Request opens one review. Omitting the command reserves a value only.
// Keep completed IDs until revocation, so a delayed retry cannot reopen one.
func (a Agent) Request(id, key, reason string, cmd *Command) (Receipt, error) {
	b := a.run
	if b == nil {
		return Receipt{}, ErrUnavailable
	}
	if !identifier.MatchString(id) || !identifier.MatchString(key) || len(reason) > 512 || strings.TrimSpace(reason) == "" || !visible(reason) {
		return Receipt{}, ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expire()
	if b.ctx.Err() != nil || b.target.SandboxID() != b.scope.Sandbox {
		return Receipt{}, ErrUnavailable
	}
	if r := b.requests[id]; r != nil {
		if r.key != key || r.reason != reason || r.deferred != (cmd == nil) || cmd != nil && !same(r.command, cmd) {
			return Receipt{}, ErrConflict
		}
		return r.Receipt, nil
	}
	if b.active != nil || len(b.requests) >= maxRequests {
		return Receipt{}, ErrBusy
	}
	if cmd != nil && !b.accepts(*cmd) {
		return Receipt{}, ErrUnavailable
	}
	if b.ctx.Err() != nil {
		return Receipt{}, ErrUnavailable
	}
	r := &request{
		Receipt: Receipt{Ref: rand.Text(), State: Pending, Expires: time.Now().Add(lifetime)},
		key:     key, reason: reason, decision: rand.Text(),
		command: clone(cmd), deferred: cmd == nil,
	}
	b.requests[id] = r
	b.active = r
	r.timer = time.AfterFunc(lifetime, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.expire()
	})
	return r.Receipt, nil
}

// Propose consumes no input and allows no command substitution on retry.
func (a Agent) Propose(ref string, cmd Command) (Receipt, error) {
	b := a.run
	if b == nil {
		return Receipt{}, ErrUnavailable
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.lookup(ref)
	if r == nil {
		return Receipt{}, ErrUnavailable
	}
	if r.deferred && same(r.command, &cmd) {
		return r.Receipt, nil
	}
	if r.State != Ready {
		return Receipt{}, ErrConflict
	}
	if !b.accepts(cmd) {
		return Receipt{}, ErrUnavailable
	}
	r.command = clone(&cmd)
	r.State = Approval
	r.decision = rand.Text()
	return r.Receipt, nil
}

func (a Agent) Status(ref string) (Receipt, error) {
	b := a.run
	if b == nil {
		return Receipt{}, ErrUnavailable
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if r := b.lookup(ref); r != nil {
		return r.Receipt, nil
	}
	return Receipt{}, ErrUnavailable
}

func (b *binding) lookup(ref string) *request {
	b.expire()
	if b.ctx.Err() == nil {
		for _, r := range b.requests {
			if r.Ref == ref {
				return r
			}
		}
	}
	return nil
}

// Latch any failed recheck. Restoring access or reconnecting must never
// revive the old channel, even if all the public identifiers match again.
func (b *binding) recheck() {
	if b.ctx.Err() == nil && b.current != nil && (!b.current() || b.target.SandboxID() != b.scope.Sandbox) {
		b.revoke()
	}
}

// The binding lock guards every transition, including timer callbacks.
func (b *binding) expire() {
	b.recheck()
	r := b.active
	if r != nil && r.State != Running && (b.ctx.Err() != nil || !time.Now().Before(r.Expires) || b.target.SandboxID() != b.scope.Sandbox) {
		b.finish(r, Expired)
	}
}

func (b *binding) finish(r *request, state State) {
	r.timer.Stop()
	clear(r.line)
	r.line = nil
	r.saved = selection{}
	r.decision = ""
	r.State = state
	b.active = nil
}

func (o Owner) Review() (Review, error) {
	b := o.run
	if b == nil {
		return Review{}, ErrUnavailable
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expire()
	r := b.active
	if r == nil || r.decision == "" {
		return Review{}, ErrUnavailable
	}
	return Review{
		Scope: b.scope, Receipt: r.Receipt, Key: r.key, Reason: r.reason,
		Decision: r.decision, Command: clone(r.command),
	}, nil
}

// Decide takes ownership of value even on error. Approval of a deferred
// command must supply no value. The previous decision is already spent.
func (o Owner) Decide(decision string, allow bool, value []byte) (Receipt, error) {
	defer clear(value)
	b := o.run
	if b == nil {
		return Receipt{}, ErrUnavailable
	}
	b.mu.Lock()
	if allow && b.active != nil && b.active.saved.source != nil {
		b.mu.Unlock()
		return Receipt{}, ErrConflict
	}
	r, err := b.decideLocked(decision, allow, value)
	if err != nil {
		b.mu.Unlock()
		return Receipt{}, err
	}
	if r.State != Running {
		result := r.Receipt
		b.mu.Unlock()
		return result, nil
	}
	return b.executeLocked(r), nil
}

// executeLocked takes the binding lock from the caller and releases it
// before dispatch. The approval has already been consumed.
func (b *binding) executeLocked(r *request) Receipt {
	line := r.line
	r.line = nil
	b.mu.Unlock()

	state := b.dispatch(*clone(r.command), line)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finish(r, state)
	return r.Receipt
}

func validInput(value []byte) bool {
	return len(value) > 0 && len(value) <= 4096 && utf8.Valid(value) && !bytes.ContainsAny(value, "\r\n\x00")
}

func (b *binding) decideLocked(decision string, allow bool, value []byte) (*request, error) {
	b.expire()
	r := b.active
	if r == nil || decision == "" || decision != r.decision {
		return nil, ErrConflict
	}
	if !allow {
		b.finish(r, Denied)
		return r, nil
	}
	if r.State == Pending {
		if !validInput(value) {
			return nil, ErrInvalid
		}
		r.line = make([]byte, len(value)+1)
		copy(r.line, value)
		clear(value)
		r.line[len(r.line)-1] = '\n'
	} else if len(value) != 0 {
		return nil, ErrInvalid
	}
	r.decision = ""
	if r.command == nil {
		r.State = Ready
		return r, nil
	}

	// Spend approval under lock before crossing the adapter boundary. Once
	// started, status reads and competing decisions must never block on I/O.
	r.timer.Stop()
	r.State = Running
	return r, nil
}

func (b *binding) dispatch(cmd Command, line []byte) State {
	defer clear(line)
	b.recheck()
	ctx, cancel := context.WithTimeout(b.ctx, time.Minute)
	defer cancel()
	if ctx.Err() != nil || !b.accepts(cmd) {
		return Failed
	}
	result := b.target.Run(ctx, cmd, bytes.NewReader(line))
	if ctx.Err() != nil || result != Succeeded && result != Failed {
		return Unknown
	}
	return result
}
