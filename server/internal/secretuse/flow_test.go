package secretuse_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/storetest"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/secretuse/ownerproof"
	"github.com/flexdinesh/stage/server/internal/secretuse/testdata/authenticator"
)

const origin = "https://vault.example.org"

// One disposable launch and one request. Only the broker sees both endpoints.
// The private in-memory reference and decision never leave it. The durable
// UUIDs identify the corresponding immutable review on the test device.
type flow struct {
	ctx      context.Context
	cancel   context.CancelFunc
	store    *db.Store
	receipts db.SecretUseStore
	agent    secretuse.Agent
	owner    secretuse.Owner
	access   ownerproof.Access
	verifier ownerproof.Verifier
	sign     func(*testing.T, json.RawMessage) []byte

	deciding atomic.Bool
	local    secretuse.Receipt
	row      db.SecretReceipt
}

func launch(t *testing.T, target secretuse.Target, cmd *secretuse.Command) *flow {
	t.Helper()
	s, viewer, run, dst := storetest.ConfirmedSecretRun(t, dbtest.Engine)
	ctx, cancel := context.WithCancel(viewer)
	t.Cleanup(cancel)
	scope := secretuse.Scope{
		Installation: run.Installation, Registration: run.Registration, Sandbox: target.SandboxID(),
		ExecutionID: rand.Text(), ProjectID: run.ProjectID, TaskID: run.TaskID, Attempt: run.Attempt,
		Owner: run.Owner, Session: run.Session,
	}
	attach, owner := secretuse.PrepareLaunch(t, ctx, func() (secretuse.Scope, bool) {
		return scope, ctx.Err() == nil
	}, target)
	agent, err := attach(t.Context(), secretuse.RootEvidence(scope))
	if err != nil {
		t.Fatal(err)
	}

	r := dst.Registration
	account := principal.AccountID(run.Owner.InitiatorUserID)
	task, err := s.GetTask(ctx, run.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	f := &flow{
		ctx: ctx, cancel: cancel, store: s, agent: agent, owner: *owner,
		receipts: s.SecretUses(run, auth.New(s, origin, nil).StartAccess),
		access: ownerproof.Access{
			Mode: contract.AccessClaimed, Origin: origin, Run: run, Destination: dst,
			Credential: principal.Credential{Audience: principal.AudienceBrowser, Account: principal.Account{
				Installation: r.Installation, ID: account, Status: principal.AccountActive, Role: principal.InstanceMember}},
			Memberships: []principal.Membership{{Installation: r.Installation, Team: r.Team, Account: account,
				Status: principal.MembershipActive, Role: principal.TeamMember}},
			Work: principal.Work{Installation: r.Installation, Team: r.Team, Owner: principal.AccountID(task.CreatedBy), Visibility: principal.VisibilityTeam},
		},
	}
	root, issuer, key, cose := authenticator.Keys(t)
	pin := ownerproof.Pin{Installation: run.Installation, Origin: origin, TeamID: run.Owner.TeamID, AccountID: int64(account), Generation: 1}
	record := ownerproof.Enrollment{Pin: pin, UserHandle: []byte(rand.Text()), CredentialID: []byte(rand.Text()), PublicKey: cose}
	f.verifier, err = ownerproof.New(root, pin, record, authenticator.Sign(t, issuer, record))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.verifier.Revoke)
	var counter uint32
	f.sign = func(t *testing.T, options json.RawMessage) []byte {
		t.Helper()
		var request protocol.CredentialAssertion
		if err := json.Unmarshal(options, &request); err != nil {
			t.Fatal(err)
		}
		client := protocol.CollectedClientData{Type: protocol.AssertCeremony, Origin: origin, Challenge: request.Response.Challenge.String()}
		counter++
		return authenticator.Assertion(t, key, record.CredentialID, record.UserHandle, "vault.example.org", client, 5, counter)
	}

	f.local, err = agent.Request("request", "example", "verify disposable input", cmd)
	if err != nil {
		t.Fatal(err)
	}
	f.row, err = f.receipts.Request(ctx, uuid.New(), uuid.New(), cmd == nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The adapter serializes proposals. A retry must match the pinned command
// and reuses its existing revision. Neither step extends the first deadline.
func (f *flow) propose(cmd secretuse.Command) error {
	if _, err := f.status(); err != nil {
		return err
	}
	local, err := f.agent.Propose(f.local.Ref, cmd)
	if err != nil {
		return err
	}
	if f.local.State == secretuse.Approval {
		return nil
	}
	row, err := f.receipts.Propose(f.ctx, f.row.Ref, f.row.Revision, uuid.New())
	if err != nil || row.State != string(local.State) || row.Expires != f.row.Expires {
		f.cancel()
		return secretuse.ErrUnavailable
	}
	f.local, f.row = local, row
	return nil
}

func (f *flow) status() (secretuse.Receipt, error) {
	local, err := f.agent.Status(f.local.Ref)
	if err != nil {
		return secretuse.Receipt{}, err
	}
	row, err := f.receipts.Status(f.ctx, f.row.Ref)
	if err != nil || row.Revision != f.row.Revision || row.State == "expired" {
		f.cancel()
		return secretuse.Receipt{}, secretuse.ErrUnavailable
	}
	if row.State != string(local.State) {
		return secretuse.Receipt{}, secretuse.ErrUnavailable
	}
	local.Ref = row.Ref.String()
	return local, nil
}

// Resolve the live review on both sides of the challenge. Never take a
// revision, operation, scope or command from the assertion submitter.
func (f *flow) review(allow bool) (ownerproof.Access, ownerproof.Transaction, string, error) {
	var tx ownerproof.Transaction
	a := f.access
	var err error
	a.Attempt, err = f.store.Attempt(f.ctx, a.Run.TaskID, a.Run.Attempt)
	if err != nil {
		f.cancel()
		return a, tx, "", secretuse.ErrUnavailable
	}
	v, err := f.owner.Review()
	if err != nil || v.Receipt != f.local {
		return a, tx, "", secretuse.ErrUnavailable
	}
	receipt, err := f.status()
	if err != nil || receipt.State != v.Receipt.State || f.row.Decision == uuid.Nil {
		return a, tx, "", secretuse.ErrUnavailable
	}
	private := v.Decision
	v.Receipt, v.Decision = receipt, f.row.Decision.String()
	tx = ownerproof.Transaction{Review: v, Revision: f.row.Revision, Operation: ownerproof.Use, Allow: allow}
	if v.Command == nil {
		tx.Operation = ownerproof.SupplyOnly
	}
	return a, tx, private, nil
}

func (f *flow) challenge(t *testing.T, allow bool) []byte {
	t.Helper()
	a, tx, _, err := f.review(allow)
	if err != nil {
		t.Fatal(err)
	}
	options, err := f.verifier.Begin(a, tx)
	if err != nil {
		t.Fatal(err)
	}
	return f.sign(t, options)
}

func (f *flow) decide(allow bool, assertion, value []byte) (secretuse.Receipt, error) {
	defer clear(value)
	// Admit one submission per binding at a time. Competing retries must
	// neither queue private input nor race the live checks of the winner.
	if !f.deciding.CompareAndSwap(false, true) {
		return secretuse.Receipt{}, secretuse.ErrConflict
	}
	defer f.deciding.Store(false)
	a, tx, private, err := f.review(allow)
	if err != nil {
		return secretuse.Receipt{}, err
	}
	if allow && tx.Review.Receipt.State == secretuse.Pending {
		if !secretuse.ValidInput(value) {
			return secretuse.Receipt{}, secretuse.ErrInvalid
		}
	} else if len(value) != 0 {
		return secretuse.Receipt{}, secretuse.ErrInvalid
	}
	if err := f.verifier.Verify(a, tx, assertion); err != nil {
		return secretuse.Receipt{}, err
	}
	row, err := f.receipts.Decide(f.ctx, f.row.Ref, tx.Revision, f.row.Decision, tx.Allow)
	if err != nil {
		f.cancel()
		return secretuse.Receipt{}, secretuse.ErrUnavailable
	}
	// A verified assertion alone never reaches the custodian. Only committed
	// running and a fresh receiver permit allow the call that can open stdin.
	switch {
	case !tx.Allow && row.State == "denied":
	case tx.Allow && tx.Operation == ownerproof.SupplyOnly && row.State == "ready":
	case tx.Allow && tx.Operation == ownerproof.Use && row.State == "running":
		ok, err := f.receipts.Receive(f.ctx, row.Ref, row.Revision, row.ExecutionID)
		if err != nil || !ok {
			f.cancel()
			return secretuse.Receipt{}, secretuse.ErrUnavailable
		}
	default:
		f.cancel()
		return secretuse.Receipt{}, secretuse.ErrUnavailable
	}
	out, err := f.owner.Decide(private, tx.Allow, value)
	if err != nil {
		f.cancel()
		return secretuse.Receipt{}, secretuse.ErrUnavailable
	}
	if row.State == "running" {
		if _, err := f.receipts.Finish(f.ctx, row.Ref, row.ExecutionID, string(out.State)); err != nil {
			f.cancel()
			return secretuse.Receipt{}, secretuse.ErrUnavailable
		}
	}
	return f.status()
}

func TestVerifiedIsolatedUse(t *testing.T) {
	target := secretuse.BuildSandbox(t)
	for _, deferred := range []bool{false, true} {
		cmd := secretuse.ProbeCommand()
		initial := &cmd
		if deferred {
			initial = nil
		}
		f := launch(t, target, initial)
		sample := rand.Text()[:16] + rand.Text()[:16]
		value := []byte(sample + sample)
		first := f.challenge(t, true)
		out, err := f.decide(true, first, value)
		if err != nil || !bytes.Equal(value, make([]byte, len(value))) {
			t.Fatal("input rejected or retained", err)
		}
		if deferred {
			if out.State != secretuse.Ready || f.propose(cmd) != nil || f.propose(cmd) != nil {
				t.Fatal("missing ready receipt or immutable proposal")
			}
			cmd.Args[0] = "changed"
			if !errors.Is(f.propose(cmd), secretuse.ErrConflict) {
				t.Fatal("changed proposal accepted")
			}
			f.challenge(t, true)
			if _, err := f.decide(true, first, nil); err != ownerproof.ErrDenied {
				t.Fatal("supply proof permitted use")
			}
			out, err = f.decide(true, f.challenge(t, true), nil)
		}
		if err != nil || out.State != secretuse.Succeeded || out.Ref != f.row.Ref.String() || out.Expires != f.local.Expires {
			t.Fatal("wrong final receipt", err)
		}
		if again, err := f.status(); err != nil || again != out {
			t.Fatal("lost final acknowledgement")
		}
	}
}

func refuse(context.Context, secretuse.Command, io.Reader) secretuse.State {
	panic("unexpected delivery")
}

func TestVerifiedDecision(t *testing.T) {
	cmd := secretuse.ProbeCommand()
	f := launch(t, secretuse.TestConsumer(refuse), &cmd)
	proof := f.challenge(t, false)
	if _, err := f.decide(true, proof, []byte("sample")); err != ownerproof.ErrDenied {
		t.Fatal("denial converted to approval")
	}
	if _, err := f.decide(true, nil, []byte("sample")); err != ownerproof.ErrDenied {
		t.Fatal("missing proof accepted")
	}
	if out, err := f.decide(false, f.challenge(t, false), nil); err != nil || out.State != secretuse.Denied {
		t.Fatal("denial failed", err)
	}
}

func TestParallelVerifiedUse(t *testing.T) {
	cmd := secretuse.ProbeCommand()
	var calls, wins atomic.Int32
	var f *flow
	f = launch(t, secretuse.TestConsumer(func(_ context.Context, _ secretuse.Command, _ io.Reader) secretuse.State {
		calls.Add(1)
		row, err := f.receipts.Status(f.ctx, f.row.Ref)
		if err != nil || row.State != "running" || row.ExecutionID == uuid.Nil {
			t.Error("consumer ran before decision committed")
		}
		if ok, err := f.receipts.Receive(f.ctx, row.Ref, row.Revision, row.ExecutionID); ok || !errors.Is(err, db.ErrSecretConflict) {
			t.Error("consumer ran before receiver permit")
		}
		return "untrusted detail"
	}), &cmd)
	proof := f.challenge(t, true)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			value := []byte("sample")
			out, err := f.decide(true, proof, value)
			if !bytes.Equal(value, make([]byte, len(value))) {
				t.Error("retained input")
			}
			if err != nil && err != secretuse.ErrConflict && err != secretuse.ErrUnavailable {
				t.Error("unexpected decision failure", err)
			}
			if err == nil {
				wins.Add(1)
				if out.State != secretuse.Unknown {
					t.Error("leaked receiver detail")
				}
			}
		})
	}
	group.Wait()
	if wins.Load() != 1 || calls.Load() != 1 {
		t.Fatalf("committed decisions = %d, receiver calls = %d, want one each", wins.Load(), calls.Load())
	}
}

func TestRevokedUse(t *testing.T) {
	for _, cause := range []string{"sign out", "stop", "reassignment", "restart"} {
		t.Run(cause, func(t *testing.T) {
			f := launch(t, secretuse.TestConsumer(refuse), nil)
			if _, err := f.decide(true, f.challenge(t, true), []byte("sample")); err != nil {
				t.Fatal(err)
			}
			if err := f.propose(secretuse.ProbeCommand()); err != nil {
				t.Fatal(err)
			}
			proof := f.challenge(t, true)
			run := f.access.Run
			switch cause {
			case "sign out":
				f.cancel()
			case "stop":
				if _, err := f.store.RequestStop(f.ctx, run.TaskID, run.Attempt, &run.Owner.InitiatorUserID); err != nil {
					t.Fatal(err)
				}
			case "reassignment":
				if _, err := f.store.TransitionTask(f.ctx, db.Transition{TaskID: run.TaskID, To: db.StateFailed}); err != nil {
					t.Fatal(err)
				}
				claim := db.Transition{TaskID: run.TaskID, From: []db.TaskState{db.StateFailed}, To: db.StateLaunching, BeginAttempt: true}
				result, err := f.store.ClaimLaunch(f.ctx, claim, auth.New(f.store, origin, nil).StartAccess)
				if err != nil || !result.Changed || result.Attempt == run.Attempt {
					t.Fatal("replacement attempt", err)
				}
			case "restart":
				if err := f.store.RecoverSecretUses(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.decide(true, proof, nil); err == nil {
				t.Fatal("released after revocation")
			}
			if _, err := f.agent.Status(f.local.Ref); err == nil {
				t.Fatal("revoked binding remained readable")
			}
		})
	}
}

func TestLostReceiverAcknowledgement(t *testing.T) {
	cmd := secretuse.ProbeCommand()
	var f *flow
	calls := 0
	f = launch(t, secretuse.TestConsumer(func(_ context.Context, _ secretuse.Command, input io.Reader) secretuse.State {
		if n, err := io.Copy(io.Discard, input); err != nil || n == 0 {
			t.Fatal("expected delivery")
		}
		calls++
		// The effect occurred. Lose the channel before reporting the outcome.
		f.cancel()
		return secretuse.Succeeded
	}), &cmd)
	proof := f.challenge(t, true)
	if _, err := f.decide(true, proof, []byte("sample")); err != secretuse.ErrUnavailable || calls != 1 {
		t.Fatal("lost response reported as success")
	}
	// Reconcile metadata under the original viewer after exclusive recovery.
	// The channel and any authority to execute are gone.
	ctx := context.WithoutCancel(f.ctx)
	if err := f.store.RecoverSecretUses(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := f.receipts.Status(ctx, f.row.Ref)
	if err != nil || row.State != "unknown" || row.ExecutionID == uuid.Nil {
		t.Fatal("uncertain dispatch not reconciled")
	}
	if ok, err := f.receipts.Receive(ctx, row.Ref, row.Revision, row.ExecutionID); ok || !errors.Is(err, db.ErrSecretConflict) {
		t.Fatal("duplicate permit after recovery")
	}
	if _, err := f.decide(true, proof, []byte("sample")); err == nil || calls != 1 {
		t.Fatal("replayed an uncertain use")
	}
}
