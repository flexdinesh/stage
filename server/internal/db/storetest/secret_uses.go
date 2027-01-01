package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/google/uuid"
)

func init() {
	register("SecretUseReplay", caseSecretUseReplay)
	register("SecretUseRecovery", caseSecretUseRecovery)
	register("SecretUseScope", caseSecretUseScope)
	register("SecretUseBounds", caseSecretUseBounds)
}

// ConfirmedSecretRun provides the same disposable team, connection grant
// and confirmed attempt to the isolated delivery proof as the storage suite.
func ConfirmedSecretRun(t *testing.T, open Factory) (*db.Store, context.Context, db.SecretRun, principal.Destination) {
	t.Helper()
	w, ctx, run := secretRun(t, open)
	installation, team := principal.InstallationID(run.Installation), principal.TeamID(w.blue)
	machine, conn := principal.MachineID(w.laptop), principal.ConnectionID(w.laptopConn)
	return w.s, ctx, run, principal.Destination{
		Registration: principal.Registration{Installation: installation, Team: team, Machine: machine,
			Owner: principal.AccountID(w.alice), Device: run.Registration},
		Connection: principal.Connection{ID: conn, Registration: machine},
		Grants: []principal.Grant{{Installation: installation, Team: team, Machine: machine,
			Connection: conn, Grantee: principal.Grantee{Account: principal.AccountID(w.dave)}}},
	}
}

func secretRun(t *testing.T, open Factory) (*stopWorld, context.Context, db.SecretRun) {
	t.Helper()
	w := newStopWorld(t, open)
	ctx := as(w.blue, w.dave)
	a, err := w.s.Attempt(ctx, w.task, w.attempt)
	if err != nil {
		t.Fatal(err)
	}
	d, err := w.s.LaunchDestination(ctx, w.task, w.attempt)
	if err != nil {
		t.Fatal(err)
	}
	ref := db.SessionRef{ConnectionID: w.laptopConn, ExternalSessionID: "run"}
	if err := w.s.FinishAttempt(ctx, a, execution.Observation{Session: ref, Project: d.ExternalProjectID, State: "running", Active: true}, false); err != nil {
		t.Fatal(err)
	}
	a, err = w.s.Attempt(ctx, w.task, w.attempt)
	if err != nil || a.Identity == nil {
		t.Fatalf("confirmed attempt: %v", err)
	}
	r := db.SecretRun{TaskID: w.task, ProjectID: w.project, Attempt: w.attempt, AttemptRevision: a.Revision, Owner: *a.Identity, Session: ref, Binding: uuid.New()}
	if err := w.e.Read(ctx, func(tx store.Tx) error {
		i, err := tx.Access().Installation(ctx)
		if err != nil {
			return err
		}
		reg, err := tx.Scopes().Registration(ctx, w.laptop)
		r.Installation, r.Registration = i.ID, reg.IdentityKey
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return w, ctx, r
}

func caseSecretUseReplay(t *testing.T, open Factory) {
	w, ctx, run := secretRun(t, open)
	s := w.s.SecretUses(run, grantAccess)
	id, rev, proposal := uuid.New(), uuid.New(), uuid.New()
	before := time.Now().Add(10 * time.Minute).Truncate(time.Microsecond)
	var replies [4]db.SecretReceipt
	for _, err := range race(len(replies), func(i int) error {
		var err error
		replies[i], err = s.Request(ctx, id, rev, true)
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	r := replies[0]
	if r.Ref == uuid.Nil || r.Decision == uuid.Nil || r.State != "pending_input" || r.Expires.Before(before) || r.Expires.After(time.Now().Add(10*time.Minute)) {
		t.Fatalf("initial review %+v", r)
	}
	for _, reply := range replies {
		if reply != r {
			t.Fatal("lost request reply changed review")
		}
	}
	if _, err := s.Request(ctx, id, uuid.New(), true); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("changed snapshot: %v", err)
	}
	if _, err := s.Request(ctx, id, rev, false); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("changed mode: %v", err)
	}
	if _, err := s.Request(ctx, uuid.New(), rev, true); !errors.Is(err, db.ErrSecretBusy) {
		t.Fatalf("second open request: %v", err)
	}
	ready, err := s.Decide(ctx, r.Ref, rev, r.Decision, true)
	if err != nil || ready.State != "ready" || ready.Decision != uuid.Nil || ready.ExecutionID != uuid.Nil {
		t.Fatalf("reserve %+v %v", ready, err)
	}
	review, err := s.Propose(ctx, r.Ref, rev, proposal)
	if err != nil || review.State != "pending_approval" || review.Decision == r.Decision || review.Revision != proposal || review.Expires != r.Expires {
		t.Fatalf("proposal %+v %v", review, err)
	}
	if again, err := s.Propose(ctx, r.Ref, rev, proposal); err != nil || again != review {
		t.Fatalf("proposal retry %+v %v", again, err)
	}
	if _, err := s.Propose(ctx, r.Ref, rev, uuid.New()); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("substitution: %v", err)
	}
	for _, bad := range [][2]uuid.UUID{{rev, review.Decision}, {proposal, r.Decision}} {
		if _, err := s.Decide(ctx, r.Ref, bad[0], bad[1], true); !errors.Is(err, db.ErrSecretConflict) {
			t.Fatalf("stale decision: %v", err)
		}
	}
	// Independent devices spend the same review. Lose the winner's response.
	assertWinner := func(errs []error) {
		t.Helper()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else if !errors.Is(err, db.ErrSecretConflict) {
				t.Fatal(err)
			}
		}
		if won != 1 {
			t.Fatalf("got %d permits", won)
		}
	}
	assertWinner(race(5, func(int) error {
		_, err := s.Decide(ctx, r.Ref, proposal, review.Decision, true)
		return err
	}))
	running, err := s.Request(ctx, id, rev, true)
	if err != nil || running.Ref != r.Ref || running.State != "running" || running.ExecutionID == uuid.Nil || running.Expires != r.Expires {
		t.Fatalf("lost response %+v %v", running, err)
	}
	exec := running.ExecutionID
	if ok, err := s.Receive(ctx, r.Ref, rev, exec); ok || !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("stale execution: %v %v", ok, err)
	}
	if ok, err := s.Receive(ctx, r.Ref, proposal, uuid.New()); ok || !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("wrong execution: %v %v", ok, err)
	}
	if _, err := s.Finish(ctx, r.Ref, exec, "succeeded"); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("effect before receipt: %v", err)
	}
	assertWinner(race(5, func(int) error {
		ok, err := s.Receive(ctx, r.Ref, proposal, exec)
		if ok != (err == nil) {
			return errors.New("inconsistent receiver permit")
		}
		return err
	}))
	if _, err := s.Finish(ctx, r.Ref, exec, "other"); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("unbounded outcome: %v", err)
	}
	for range 2 {
		end, err := s.Finish(ctx, r.Ref, exec, "succeeded")
		if err != nil || end.State != "succeeded" || end.ExecutionID != exec {
			t.Fatalf("lost final reply %+v %v", end, err)
		}
	}
	if _, err := s.Finish(ctx, r.Ref, exec, "failed"); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("conflicting receipt: %v", err)
	}
	if ok, _ := s.Receive(ctx, r.Ref, proposal, exec); ok {
		t.Fatal("replayed effect")
	}
}

func caseSecretUseRecovery(t *testing.T, open Factory) {
	w, ctx, run := secretRun(t, open)
	s := w.s.SecretUses(run, grantAccess)
	for _, window := range []string{"pending", "ready", "approval", "sent", "uncertain", "received", "finished"} {
		id, rev := uuid.New(), uuid.New()
		r, err := s.Request(ctx, id, rev, window == "ready" || window == "approval")
		if err != nil {
			t.Fatal(err)
		}
		want := "expired"
		if window != "pending" {
			r, err = s.Decide(ctx, r.Ref, rev, r.Decision, true)
			if err != nil {
				t.Fatal(err)
			}
		}
		if window == "approval" {
			r, err = s.Propose(ctx, r.Ref, rev, uuid.New())
			if err != nil {
				t.Fatal(err)
			}
		}
		if window == "uncertain" {
			want = "unknown"
			if _, err := s.Finish(ctx, r.Ref, r.ExecutionID, want); err != nil {
				t.Fatal(err)
			}
			if ok, _ := s.Receive(ctx, r.Ref, rev, r.ExecutionID); ok {
				t.Fatal("late delivery after uncertain send")
			}
		}
		if window == "sent" || window == "received" || window == "finished" {
			want = "unknown"
			if window != "sent" {
				if ok, err := s.Receive(ctx, r.Ref, rev, r.ExecutionID); !ok || err != nil {
					t.Fatalf("receive: %v", err)
				}
			}
			if window == "finished" {
				want = "failed"
				if _, err := s.Finish(ctx, r.Ref, r.ExecutionID, want); err != nil {
					t.Fatal(err)
				}
			}
		}
		restarted := db.NewStore(w.e)
		for range 2 {
			if err := restarted.RecoverSecretUses(ctx); err != nil {
				t.Fatal(err)
			}
		}
		s = restarted.SecretUses(run, grantAccess)
		got, err := s.Status(ctx, r.Ref)
		if err != nil || got.State != want || got.Decision != uuid.Nil || got.ExecutionID != r.ExecutionID {
			t.Fatalf("%s recovery %+v %v", window, got, err)
		}
		if _, err := s.Decide(ctx, r.Ref, r.Revision, r.Decision, true); !errors.Is(err, db.ErrSecretConflict) {
			t.Fatalf("%s: reused approval: %v", window, err)
		}
		if ok, err := s.Receive(ctx, r.Ref, r.Revision, r.ExecutionID); ok || !errors.Is(err, db.ErrSecretConflict) {
			t.Fatalf("%s: replay after recovery: %v", window, err)
		}
	}
}

func caseSecretUseScope(t *testing.T, open Factory) {
	w, ctx, run := secretRun(t, open)
	s := w.s.SecretUses(run, grantAccess)
	r, err := s.Request(ctx, uuid.New(), uuid.New(), false)
	if err != nil {
		t.Fatal(err)
	}
	hidden := func(ctx context.Context, other db.SecretRun) {
		t.Helper()
		if _, err := w.s.SecretUses(other, grantAccess).Status(ctx, r.Ref); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("visible outside verified run: %v", err)
		}
	}
	hidden(w.redCtx, run)
	hidden(w.aliceCtx, run)
	hidden(t.Context(), run)
	hidden(db.WithWorkViewer(ctx, db.WorkViewer{TeamID: w.blue, AccountID: w.dave, Agent: true}), run)
	for _, alter := range []func(*db.SecretRun){
		func(r *db.SecretRun) { r.Binding = uuid.New() },
		func(r *db.SecretRun) { r.AttemptRevision++ },
		func(r *db.SecretRun) { r.Session.ExternalSessionID = "other" },
		func(r *db.SecretRun) { r.Registration = "other" },
		func(r *db.SecretRun) { r.Installation = "other" },
		func(r *db.SecretRun) { r.ProjectID = w.redProject },
	} {
		other := run
		alter(&other)
		hidden(ctx, other)
	}
	putMembership(t, w.s, w.blue, w.dave, store.TeamMember, store.MembershipRemoved)
	hidden(ctx, run)
	if _, err := s.Decide(ctx, r.Ref, r.Revision, r.Decision, true); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("revoked decision: %v", err)
	}
	putMembership(t, w.s, w.blue, w.dave, store.TeamMember, store.MembershipActive)
	if _, err := s.Status(ctx, r.Ref); err != nil {
		t.Fatalf("test requires access before replacement: %v", err)
	}
	if _, err := w.s.TransitionTask(t.Context(), db.Transition{TaskID: w.task, To: db.StateFailed}); err != nil {
		t.Fatal(err)
	}
	res, err := w.claim(ctx, w.task)
	if err != nil || res.Attempt == run.Attempt {
		t.Fatalf("replacement %+v %v", res, err)
	}
	hidden(ctx, run)
	a, err := w.s.Attempt(ctx, w.task, res.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	d, err := w.s.LaunchDestination(ctx, w.task, res.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	run.Session.ExternalSessionID = "replacement"
	if err := w.s.FinishAttempt(ctx, a, execution.Observation{Session: run.Session, Project: d.ExternalProjectID, State: "running", Active: true}, false); err != nil {
		t.Fatal(err)
	}
	run.Attempt = res.Attempt
	run.Binding = uuid.New()
	hidden(ctx, run)
	if _, err := s.Decide(ctx, r.Ref, r.Revision, r.Decision, true); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("replaced attempt: %v", err)
	}
}

func caseSecretUseBounds(t *testing.T, open Factory) {
	w, ctx, run := secretRun(t, open)
	s := w.s.SecretUses(run, grantAccess)
	// Seed a past deadline without sleeping or trusting an agent clock.
	past := store.SecretUse{TaskID: w.task, Attempt: w.attempt, Binding: run.Binding, RequestID: uuid.New(), Ref: uuid.New(),
		Revision: uuid.New(), Decision: uuid.New(), State: "pending_input", Expires: time.Now().Add(-time.Second).UTC().Truncate(time.Microsecond)}
	if err := w.e.Write(ctx, func(tx store.Tx) error { return tx.SecretUses().Insert(ctx, past) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(ctx, past.Ref, past.Revision, past.Decision, true); !errors.Is(err, db.ErrSecretConflict) {
		t.Fatalf("expired permit: %v", err)
	}
	for range 31 {
		r, err := s.Request(ctx, uuid.New(), uuid.New(), false)
		if err != nil {
			t.Fatal(err)
		}
		end, err := s.Decide(ctx, r.Ref, r.Revision, r.Decision, false)
		if err != nil || end.State != "denied" || end.ExecutionID != uuid.Nil {
			t.Fatalf("denial %+v %v", end, err)
		}
	}
	if _, err := s.Request(ctx, uuid.New(), uuid.New(), false); !errors.Is(err, db.ErrSecretBusy) {
		t.Fatalf("evicted receipt: %v", err)
	}
	if end, err := s.Request(ctx, past.RequestID, past.Revision, false); err != nil || end.Ref != past.Ref || end.State != "expired" || end.Expires != past.Expires {
		t.Fatalf("oldest retry %+v %v", end, err)
	}
}
