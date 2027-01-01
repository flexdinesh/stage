package secretuse

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/google/uuid"
)

// Provider resolves the operator's local pin. No caller-supplied command,
// key or purpose reaches the resolver. A nil provider disables the feature.
// Change ID on ANY change of consumer, environment or policy. Run must
// revalidate the pin, consume only private stdin, honor context cancellation,
// discard output and retain neither reader nor bytes.
type Provider func(context.Context, db.HostRun) (HostTarget, bool)
type HostTarget struct {
	ID      string
	Command Command
	Run     func(context.Context, io.Reader) State
}

// ProposalSource rechecks the canonical session, independently of the consumer.
type ProposalSource func(context.Context, int64, db.SessionRef) (machine.ProposalPin, bool)

type Service struct {
	source   ProposalSource
	ctx      context.Context
	store    *db.Store
	access   db.StartAccess
	provider Provider
	worker   *workerProvider
	saved    *hostVault
	mu       sync.Mutex
	runs     map[uuid.UUID]*reviews
	pending  map[int64]reviewHint
	// Notify receives only public routing information, once per new review.
	Notify func(context.Context, int64, int, string)
}

// NewService runs once under the database ownership lock, before serving.
// No process can resume another process's review or delivery.
func NewService(ctx context.Context, store *db.Store, access db.StartAccess, provider Provider, source ProposalSource) (*Service, error) {
	if err := store.RecoverSecretUses(ctx); err != nil {
		return nil, err
	}
	return &Service{
		ctx: ctx, store: store, access: access, provider: provider, source: source,
		runs: make(map[uuid.UUID]*reviews), pending: make(map[int64]reviewHint),
	}, nil
}

// Session is scoped to one authorized HTTP operation, never cached.
type Session struct {
	s        *Service
	run      db.HostRun
	receipts db.SecretUseStore
	owner    bool
}

// Open accepts a session hint only on the public side, and only as a
// consistency check against the independently authorized task.
func (s *Service) Open(ctx context.Context, id int64, attempt int, caller *db.SessionRef) (Session, error) {
	right := db.LiveRead
	if caller == nil {
		right = db.LiveInteract
	}
	run, store, err := s.store.HostSecrets(ctx, id, attempt, s.access, right)
	if err != nil {
		return Session{}, err
	}
	if caller != nil && run.Session != *caller {
		return Session{}, db.ErrSessionUnavailable
	}
	return Session{s, run, store, caller == nil}, nil
}

type boundTarget struct {
	HostTarget
	source machine.ProposalPin
	worker program.Probe
}

func (a Session) target(ctx context.Context) (boundTarget, string) {
	if a.s.ctx.Err() != nil || ctx.Err() != nil {
		return boundTarget{}, "secret_unavailable"
	}
	if a.run.MachineID != db.LocalMachine {
		return a.workerTarget(ctx)
	}
	if a.s.provider == nil {
		return boundTarget{}, "secret_unavailable"
	}
	t, ok := a.s.provider(ctx, a.run)
	if !ok || !identifier.MatchString(t.ID) || t.Run == nil || !t.Command.Valid() {
		return boundTarget{}, "secret_unavailable"
	}
	if a.s.source == nil {
		return boundTarget{}, "secret_session_unavailable"
	}
	pin, ok := a.s.source(ctx, a.run.MachineID, a.run.Session)
	if !ok {
		return boundTarget{}, "secret_session_unavailable"
	}
	t.Command = *clone(&t.Command)
	return boundTarget{HostTarget: t, source: pin}, ""
}

func (a Session) Support(ctx context.Context) (bool, string) {
	_, code := a.target(ctx)
	return code == "", code
}

type Request struct {
	RequestID string   `json:"requestId"`
	Key       string   `json:"key"`
	Purpose   string   `json:"purpose"`
	Command   *Command `json:"command,omitempty"`
}

type Status struct {
	Ref     uuid.UUID `json:"ref"`
	State   State     `json:"state"`
	Expires time.Time `json:"expires"`
}

func status(r db.SecretReceipt, err error) (Status, error) {
	return Status{r.Ref, State(r.State), r.Expires}, err
}

type HostReview struct {
	ReviewID string `json:"reviewId"`
	Status
	TaskID       int64         `json:"taskId"`
	Attempt      int           `json:"attempt"`
	ProjectID    int64         `json:"projectId"`
	TeamID       int64         `json:"teamId"`
	AccountID    int64         `json:"accountId"`
	MachineID    int64         `json:"machineId"`
	Worker       bool          `json:"worker"`
	VaultEnabled bool          `json:"vaultEnabled"`
	Session      db.SessionRef `json:"session"`
	Target       string        `json:"target"`
	Key          string        `json:"key"`
	Purpose      string        `json:"purpose"`
	Command      *Command      `json:"command"`
	Revision     uuid.UUID     `json:"revision"`
	Decision     uuid.UUID     `json:"decision"`
}

// Serialize metadata changes per attempt only. No lock spans consumer I/O.
// The database independently fences retries, including after process loss.
type reviews struct {
	sync.Mutex
	entries map[uuid.UUID]*hostEntry
}

type hostEntry struct {
	reviewID string
	run      db.HostRun
	target   string
	source   machine.ProposalPin
	worker   program.Probe
	pin      Command
	request  Request
	row      db.SecretReceipt
	proposed *Command
	line     []byte
	live     func(context.Context) bool
}

func (e *hostEntry) forget() {
	clear(e.line)
	e.line = nil
	e.live = nil
}

func (e *hostEntry) invalidate(ctx context.Context, a Session) {
	a.s.dismiss(e)
	e.forget()
	e.row.Decision = uuid.Nil
	// Lost authority can also block this cleanup. The local tombstone
	// still prevents review, and the durable deadline remains in force.
	if a.owner && a.run == e.run {
		_ = a.receipts.ExpireHost(ctx, e.row.Ref)
		e.row.State = string(Expired)
	}
}

func (e *hostEntry) current(ctx context.Context, a Session) (HostTarget, bool) {
	if a.run != e.run || !time.Now().Before(e.row.Expires) || e.live != nil && !e.live(ctx) {
		return HostTarget{}, false
	}
	t, code := a.target(ctx)
	return t.HostTarget, code == "" && t.source == e.source && t.worker == e.worker && t.ID == e.target && same(&t.Command, &e.pin)
}

// Lock order: reviews, then Service. Never wait for an attempt while
// holding the process-wide map lock.
func (a Session) lock(create bool) *reviews {
	s, key := a.s, a.run.Binding
	for {
		s.mu.Lock()
		rs := s.runs[key]
		if rs == nil && create {
			rs = &reviews{entries: make(map[uuid.UUID]*hostEntry)}
			s.runs[key] = rs
		}
		s.mu.Unlock()
		if rs == nil {
			return nil
		}
		rs.Lock()
		s.mu.Lock()
		current := s.runs[key] == rs
		s.mu.Unlock()
		if current {
			return rs
		}
		rs.Unlock()
	}
}

func (s *Service) unlock(key uuid.UUID, rs *reviews) {
	if len(rs.entries) == 0 {
		s.mu.Lock()
		delete(s.runs, key)
		s.mu.Unlock()
	}
	rs.Unlock()
}

func (a Session) Request(ctx context.Context, in Request) (Status, error) {
	id, err := uuid.Parse(in.RequestID)
	if err != nil || id == uuid.Nil || id.String() != in.RequestID || !identifier.MatchString(in.Key) ||
		len(in.Purpose) > 512 || strings.TrimSpace(in.Purpose) == "" || !visible(in.Purpose) ||
		in.Command != nil && !in.Command.Valid() {
		return Status{}, ErrInvalid
	}
	target, code := a.target(ctx)
	if code != "" {
		return Status{}, ErrUnavailable
	}
	rs := a.lock(true)
	defer a.s.unlock(a.run.Binding, rs)
	for _, e := range rs.entries {
		if e.request.RequestID != in.RequestID {
			continue
		}
		if e.run != a.run || in.Key != e.request.Key || in.Purpose != e.request.Purpose || !same(in.Command, e.request.Command) {
			return Status{}, ErrConflict
		}
		return status(a.receipts.Status(ctx, e.row.Ref))
	}
	if in.Command != nil && !same(in.Command, &target.Command) {
		return Status{}, ErrCommand
	}
	row, err := a.receipts.Request(ctx, id, uuid.New(), in.Command == nil)
	if err != nil {
		return Status{}, err
	}
	in.Command = clone(in.Command)
	e := &hostEntry{run: a.run, target: target.ID, worker: target.worker, source: target.source, pin: target.Command, request: in, row: row}
	rs.entries[row.Ref] = e
	a.s.announce(ctx, e)
	go a.s.watch(rs, e)
	return status(row, nil)
}

var ErrCommand = errors.New("command not enabled")

func (a Session) Propose(ctx context.Context, ref uuid.UUID, cmd Command) (Status, error) {
	if !cmd.Valid() {
		return Status{}, ErrInvalid
	}
	rs := a.lock(false)
	if rs == nil {
		return Status{}, ErrConflict
	}
	defer rs.Unlock()
	e := rs.entries[ref]
	if e == nil || e.run != a.run {
		return Status{}, ErrConflict
	}
	if e.proposed != nil && same(e.proposed, &cmd) {
		return status(a.receipts.Status(ctx, ref))
	}
	if e.row.State != string(Ready) || len(e.line) == 0 {
		return Status{}, ErrConflict
	}
	if _, ok := e.current(ctx, a); !ok {
		e.invalidate(ctx, a)
		return Status{}, ErrUnavailable
	}
	if !same(&cmd, &e.pin) {
		return Status{}, ErrCommand
	}
	row, err := a.receipts.Propose(ctx, ref, e.row.Revision, uuid.New())
	if err != nil {
		return Status{}, err
	}
	e.row, e.proposed = row, clone(&cmd)
	a.s.announce(ctx, e)
	return status(row, nil)
}

func (a Session) Status(ctx context.Context, ref uuid.UUID) (Status, error) {
	return status(a.receipts.Status(ctx, ref))
}

func (a Session) Reviews(ctx context.Context) ([]HostReview, bool, error) {
	out := []HostReview{}
	if !a.owner {
		return nil, false, ErrUnavailable
	}
	rs := a.lock(false)
	if rs == nil {
		available, _ := a.Support(ctx)
		return out, available, nil
	}
	defer rs.Unlock()
	for _, e := range rs.entries {
		if e.row.Decision == uuid.Nil || e.run != a.run {
			continue
		}
		if _, ok := e.current(ctx, a); !ok || e.proposed != nil && len(e.line) == 0 {
			e.invalidate(ctx, a)
			continue
		}
		row, err := a.receipts.Status(ctx, e.row.Ref)
		if err != nil {
			return nil, false, err
		}
		if row.Decision != e.row.Decision || row.Revision != e.row.Revision {
			continue
		}
		cmd := e.request.Command
		if e.proposed != nil {
			cmd = e.proposed
		}
		r := a.run
		out = append(out, HostReview{
			ReviewID: e.reviewID, Status: Status{row.Ref, State(row.State), row.Expires}, TaskID: r.TaskID, Attempt: r.Attempt, ProjectID: r.ProjectID,
			TeamID: r.Owner.TeamID, AccountID: r.Owner.InitiatorUserID, MachineID: r.MachineID, Session: r.Session,
			Worker: !a.LocalConsumer(), VaultEnabled: a.LocalConsumer() && a.s.saved != nil && e.request.Command != nil,
			Target: e.target, Key: e.request.Key, Purpose: e.request.Purpose, Command: clone(cmd), Revision: row.Revision, Decision: row.Decision,
		})
	}
	if len(out) > 0 {
		return out, true, nil
	}
	available, _ := a.Support(ctx)
	return out, available, nil
}
