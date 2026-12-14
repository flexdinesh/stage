package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("AgentClaimAccountBinding", caseAgentClaimAccountBinding)
	register("AgentClaimLegacyUnbound", caseAgentClaimLegacyUnbound)
}

// openClaim is task id's open claim as stored.
func openClaim(t *testing.T, e store.Engine, id int64) store.AgentClaim {
	t.Helper()
	var c store.AgentClaim
	if err := e.Read(context.Background(), func(tx store.Tx) error {
		var err error
		c, err = tx.AgentClaims().Open(context.Background(), id)
		return err
	}); err != nil {
		t.Fatalf("open claim of %d: %v", id, err)
	}
	return c
}

func wantBinding(t *testing.T, label string, c store.AgentClaim, account, team int64) {
	t.Helper()
	if account == 0 {
		if c.AccountUserID != nil || c.TeamID != nil {
			t.Fatalf("%s: claim bound to %v/%v, want unbound", label, c.AccountUserID, c.TeamID)
		}
		return
	}
	if c.AccountUserID == nil || *c.AccountUserID != account || c.TeamID == nil || *c.TeamID != team {
		t.Fatalf("%s: claim bound to %v/%v, want %d/%d", label, c.AccountUserID, c.TeamID, account, team)
	}
}

// Teams v1 (#902): a claim is bound to the verified account and team that
// made it. Another account is never its claimant or owner, with the same
// session hint or none, and a refusal names none of the holder's sessions
// or reporters. Reports stay open to every viewer, and a machine agent
// (no account) binds none.
func caseAgentClaimAccountBinding(t *testing.T, open Factory) {
	w := newVisibleWorld(t, open)
	s := w.s
	carol, alice := as(w.red, w.carol), as(w.red, w.alice)
	hint := session("shared-hint")
	carolAgent, aliceAgent, aliceBare := asAgent(carol, &hint), asAgent(alice, &hint), asAgent(alice, nil)
	exclusive := db.ClaimOptions{Exclusive: true, Reporter: &db.Reporter{Label: "carol-bot"}}

	task := w.task(t, carol, "held", "", byAgent)
	if r, err := s.ClaimTask(carolAgent, task.ID, exclusive); err != nil || !r.Created {
		t.Fatalf("carol claims: %v", err)
	}
	wantBinding(t, "carol's claim", openClaim(t, w.e, task.ID), w.carol, w.red)

	for name, ctx := range map[string]context.Context{"same session hint": aliceAgent, "no session hint": aliceBare} {
		for _, opts := range []db.ClaimOptions{{Exclusive: true}, {}} {
			var held *db.ClaimHeldError
			_, err := s.ClaimTask(ctx, task.ID, opts)
			if !errors.As(err, &held) || !held.Redacted || held.Holder.Session != nil || held.Holder.Reporter != nil || held.Holder.Sessions != nil {
				t.Fatalf("alice (%s, exclusive %v) claims carol's claim: %v %+v", name, opts.Exclusive, err, held)
			}
			if msg := err.Error(); strings.Contains(msg, hint.ExternalSessionID) || strings.Contains(msg, "carol-bot") {
				t.Fatalf("refusal discloses the holder: %s", msg)
			}
		}
	}
	// The holder still owns it.
	if again, err := s.ClaimTask(carolAgent, task.ID, db.ClaimOptions{Exclusive: true}); err != nil || again.Created {
		t.Fatalf("carol claims again: created %v %v", again.Created, err)
	}

	// Alice's report on carol's claim is allowed, but she is not its
	// claimant: the accepted result never takes carol's reporter.
	if _, err := s.ReportTask(aliceAgent, task.ID, done("done by alice", "r-bound")); err != nil {
		t.Fatalf("alice reports carol's claim: %v", err)
	}
	got, err := s.GetTask(carol, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if acc := currentAcceptance(t, s, carol, got); acc.Evidence.Reporter != nil && acc.Evidence.Reporter.Label == "carol-bot" {
		t.Fatalf("alice's report recorded carol's reporter: %+v", acc.Evidence.Reporter)
	}

	// The claimant's own report records its reporter.
	own := w.task(t, carol, "own", "", byAgent)
	if _, err := s.ClaimTask(carolAgent, own.ID, exclusive); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReportTask(carolAgent, own.ID, done("done by carol", "r-own")); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetTask(carol, own.ID); err != nil {
		t.Fatal(err)
	}
	if acc := currentAcceptance(t, s, carol, got); acc.Evidence.Reporter == nil || acc.Evidence.Reporter.Label != "carol-bot" {
		t.Fatalf("carol's own report reporter = %+v", acc.Evidence.Reporter)
	}

	// Bob's claims carry the team the request acted in.
	placeProject(t, w.e, w.blueProject, w.blue)
	blueTask, err := s.CreateTask(as(w.blue, w.bob), db.NewTask{ProjectID: w.blueProject, Title: "blue", Prompt: "p", RunBy: db.RunByAgent})
	if err != nil {
		t.Fatal(err)
	}
	bobHint := session("bob-blue")
	if _, err := s.ClaimTask(asAgent(as(w.blue, w.bob), &bobHint), blueTask.ID, db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatal(err)
	}
	wantBinding(t, "bob's blue claim", openClaim(t, w.e, blueTask.ID), w.bob, w.blue)

	// A machine agent (no account) binds none, and an account is not its
	// claimant through the same session hint.
	machine := asAgent(db.WithWorkViewer(context.Background(), db.WorkViewer{TeamID: w.red}), &hint)
	free := w.task(t, carol, "machine", "", byAgent)
	if _, err := s.ClaimTask(machine, free.ID, db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatalf("machine agent claims: %v", err)
	}
	wantBinding(t, "machine claim", openClaim(t, w.e, free.ID), 0, 0)
	var held *db.ClaimHeldError
	if _, err := s.ClaimTask(carolAgent, free.ID, db.ClaimOptions{Exclusive: true}); !errors.As(err, &held) || !held.Redacted {
		t.Fatalf("carol claims the machine agent's claim: %v", err)
	}
	if again, err := s.ClaimTask(machine, free.ID, db.ClaimOptions{Exclusive: true}); err != nil || again.Created {
		t.Fatalf("machine agent claims again: %v", err)
	}
}

// Legacy servers bind no viewer: claims stay unbound and owned by session.
func caseAgentClaimLegacyUnbound(t *testing.T, open Factory) {
	e := open(t)
	s, ctx := db.NewStore(e), context.Background()
	p := mustProject(t, s, ctx, "proj-unbound")
	a := session("legacy-a")
	task := agentTask(t, s, p.ID, "legacy")
	if _, err := s.ClaimTask(asAgent(ctx, &a), task.ID, db.ClaimOptions{Exclusive: true}); err != nil {
		t.Fatal(err)
	}
	wantBinding(t, "legacy claim", openClaim(t, e, task.ID), 0, 0)
	var held *db.ClaimHeldError
	b := session("legacy-b")
	if _, err := s.ClaimTask(asAgent(ctx, &b), task.ID, db.ClaimOptions{}); !errors.As(err, &held) || held.Redacted || held.Holder.Session == nil || *held.Holder.Session != a {
		t.Fatalf("legacy refusal names the holder: %v", err)
	}
	if again, err := s.ClaimTask(asAgent(ctx, &a), task.ID, db.ClaimOptions{}); err != nil || again.Created {
		t.Fatalf("legacy holder claims again: %v", err)
	}
}
