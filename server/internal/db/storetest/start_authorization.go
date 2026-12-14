package storetest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Start authorization (ADR 0033 "Direct start", docs/storage.md "Start
// authorization", #898): a launch claim needs visible work and a
// destination its account can use now, pins the verified initiator and
// team to the attempt, and every checkpoint save before dispatch rechecks
// that identity, serialized with grant and membership changes.

func init() {
	register("StartAuthorizationClaims", caseStartAuthorizationClaims)
	register("StartAuthorizationCheckpoints", caseStartAuthorizationCheckpoints)
	register("StartAuthorizationEligibility", caseStartAuthorizationEligibility)
	register("StartAuthorizationPersonal", caseStartAuthorizationPersonal)
}

// grantAccess is a storage-level stand-in for auth.Service.StartAccess:
// an active member uses the team's connections on registrations they own,
// hold a machine grant on (to them or the whole team), or hold that
// connection's grant on. It reads current rows in the acting transaction.
func grantAccess(team, account int64, _ bool) db.ConnectionUse {
	return func(ctx context.Context, tx db.ResourceTx) (db.Usable, error) {
		if _, err := tx.Access().ActiveMembership(ctx, team, account); errors.Is(err, store.ErrNotFound) {
			return db.UsableConnections(), nil
		} else if err != nil {
			return db.Usable{}, err
		}
		r := tx.Scopes()
		regs, err := r.TeamRegistrations(ctx, team)
		if err != nil {
			return db.Usable{}, err
		}
		conns, err := r.TeamConnections(ctx, team)
		if err != nil {
			return db.Usable{}, err
		}
		mg, err := r.TeamMachineGrants(ctx, team)
		if err != nil {
			return db.Usable{}, err
		}
		cg, err := r.TeamConnectionGrants(ctx, team)
		if err != nil {
			return db.Usable{}, err
		}
		names := func(g store.ResourceGrant) bool { return g.GranteeUserID == nil || *g.GranteeUserID == account }
		owner := map[int64]bool{}
		for _, g := range regs {
			owner[g.MachineID] = g.OwnerUserID == account
		}
		machine := map[int64]bool{}
		for _, g := range mg {
			if names(g) {
				machine[g.ResourceID] = true
			}
		}
		conn := map[int64]bool{}
		for _, g := range cg {
			if names(g) {
				conn[g.ResourceID] = true
			}
		}
		var ids []int64
		for _, c := range conns {
			isOwner, live := owner[c.MachineID]
			if live && (isOwner || machine[c.MachineID] || conn[c.ConnectionID]) {
				ids = append(ids, c.ConnectionID)
			}
		}
		return db.UsableConnections(ids...), nil
	}
}

// startWorld is the team catalog plus a second connection on Alice's
// laptop, Dave (a Blue member granted only the laptop's t3 connection) and
// Erin (a Blue member with no grant). Carol holds a machine grant on the
// laptop. Workspaces are listed on every connection.
type startWorld struct {
	*teamCatalog
	dave, erin int64
	altConn    int64
	project    int64
	redProject int64
	daveGrant  int64
}

func newStartWorld(t *testing.T, open Factory) *startWorld {
	t.Helper()
	w := &startWorld{teamCatalog: newTeamCatalog(t, open)}
	ctx := t.Context()
	w.dave = insertMember(t, w.s, "dave@example.test")
	w.erin = insertMember(t, w.s, "erin@example.test")
	putMembership(t, w.s, w.blue, w.dave, store.TeamMember, store.MembershipActive)
	putMembership(t, w.s, w.blue, w.erin, store.TeamMember, store.MembershipActive)
	w.altConn = groupConnection(t, w.s, ctx, w.laptop, "opencode")
	for _, c := range []int64{w.laptopConn, w.altConn, w.desktopConn} {
		w.project = refreshGroupWorkspaces(t, w.s, ctx, c, identityWorkspace("repo", "/src/repo", nil))["repo"]
	}
	w.redProject = refreshGroupWorkspaces(t, w.s, ctx, w.redConn, identityWorkspace("repo", "/src/repo", nil))["repo"]
	mustScopes(t, w.e, func(r store.TeamScopes) error {
		if _, err := r.PutMachineGrant(ctx, store.ResourceGrant{TeamID: w.blue, ResourceID: w.laptop, GranteeUserID: &w.carol, GrantedBy: &w.alice}, teamsNow); err != nil {
			return err
		}
		g, err := r.PutConnectionGrant(ctx, store.ResourceGrant{TeamID: w.blue, ResourceID: w.laptopConn, GranteeUserID: &w.dave, GrantedBy: &w.alice}, teamsNow)
		w.daveGrant = g.ID
		return err
	})
	return w
}

// task is Team work in Blue (the legacy default scope) on connection's repo
// workspace.
func (w *startWorld) task(t *testing.T, connection int64) db.Task {
	t.Helper()
	task, err := w.s.CreateTask(context.Background(), db.NewTask{ProjectID: w.project, ConnectionID: connection,
		WorkspaceID: db.WorkspaceID(connection, "repo", "/src/repo"), Title: "start", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func claimTransition(id int64) db.Transition {
	return db.Transition{TaskID: id, From: []db.TaskState{db.StateBacklog, db.StateFailed}, To: db.StateLaunching, BeginAttempt: true, Detail: "launch requested"}
}

func (w *startWorld) claim(ctx context.Context, id int64) (db.TransitionResult, error) {
	return w.s.ClaimLaunch(ctx, claimTransition(id), grantAccess, true)
}

// wantUnclaimed: a refused claim wrote nothing.
func (w *startWorld) wantUnclaimed(t *testing.T, label string, id int64) {
	t.Helper()
	got := getTask(t, w.s, context.Background(), id)
	if got.State != db.StateBacklog || got.LaunchAttempt != 0 {
		t.Fatalf("%s: task %+v after a refused claim", label, got)
	}
	if _, err := w.s.Attempt(context.Background(), id, 1); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("%s: refused claim left an attempt: %v", label, err)
	}
}

func wantDenied(t *testing.T, label string, err error) {
	t.Helper()
	var denied *db.ForbiddenError
	if !errors.Is(err, db.ErrStartDenied) || !errors.As(err, &denied) || denied.Code != "destination_unavailable" {
		t.Fatalf("%s: got %v, want destination_unavailable", label, err)
	}
}

// Owner, whole-machine grantee and connection-only grantee claim and pin
// their identity; a sibling connection, no grant, another team's
// connection, a removed registration, hidden work, a machine agent and an
// unattended request are refused with nothing written.
func caseStartAuthorizationClaims(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	for _, tc := range []struct {
		label      string
		account    int64
		agent      bool
		connection int64
	}{
		{"owner", w.alice, false, w.laptopConn},
		{"machine grantee, a connection added after the grant", w.carol, false, w.altConn},
		{"connection-only grantee", w.dave, false, w.laptopConn},
		{"connection-only grantee's agent", w.dave, true, w.laptopConn},
	} {
		task := w.task(t, tc.connection)
		ctx := db.WithWorkViewer(context.Background(), db.WorkViewer{TeamID: w.blue, AccountID: tc.account, Agent: tc.agent})
		res, err := w.claim(ctx, task.ID)
		if err != nil || !res.Changed {
			t.Fatalf("%s: claim %+v, %v", tc.label, res, err)
		}
		a, err := w.s.Attempt(ctx, task.ID, res.Attempt)
		kind := db.InitiatorUser
		if tc.agent {
			kind = db.InitiatorAgent
		}
		if err != nil || a.Phase != "prepared" || a.Identity == nil || *a.Identity != (db.AttemptIdentity{TeamID: w.blue, InitiatorUserID: tc.account, Kind: kind}) {
			t.Fatalf("%s: attempt %+v identity %+v, %v", tc.label, a, a.Identity, err)
		}
		if d, err := w.s.LaunchDestination(ctx, task.ID, res.Attempt); err != nil || d.ConnectionID != tc.connection {
			t.Fatalf("%s: pinned destination %+v, %v", tc.label, d, err)
		}
	}

	// Wrong-team connection on Blue work, written by a legacy path.
	wrongTeam, err := w.s.CreateTask(context.Background(), db.NewTask{ProjectID: w.project, ConnectionID: w.redConn,
		WorkspaceID: db.WorkspaceID(w.redConn, "repo", "/src/repo"), Title: "wrong team", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label   string
		viewer  *db.WorkViewer
		task    db.Task
		visible bool
	}{
		{"connection-only grantee on the sibling connection", &db.WorkViewer{TeamID: w.blue, AccountID: w.dave}, w.task(t, w.altConn), true},
		{"member without a grant", &db.WorkViewer{TeamID: w.blue, AccountID: w.erin}, w.task(t, w.laptopConn), true},
		{"machine grantee on another member's machine", &db.WorkViewer{TeamID: w.blue, AccountID: w.carol}, w.task(t, w.laptopConn), true},
		{"another team's connection", &db.WorkViewer{TeamID: w.blue, AccountID: w.alice}, wrongTeam, true},
		{"machine agent", &db.WorkViewer{TeamID: w.blue}, w.task(t, w.laptopConn), true},
		{"unattended (no viewer)", nil, w.task(t, w.laptopConn), true},
		{"another team's member", &db.WorkViewer{TeamID: w.red, AccountID: w.bob}, w.task(t, w.laptopConn), false},
	} {
		ctx := context.Background()
		if tc.viewer != nil {
			ctx = db.WithWorkViewer(ctx, *tc.viewer)
		}
		_, err := w.claim(ctx, tc.task.ID)
		if tc.label == "machine grantee on another member's machine" {
			// Carol's machine grant covers the laptop: allowed.
			if err != nil {
				t.Fatalf("%s: %v", tc.label, err)
			}
			continue
		}
		if tc.visible {
			wantDenied(t, tc.label, err)
		} else {
			wantNotFound(t, tc.label, err)
		}
		w.wantUnclaimed(t, tc.label, tc.task.ID)
	}

	// Private work of another member answers as absent.
	aliceCtx := db.WithConnectionUse(as(w.blue, w.alice), grantAccess(w.blue, w.alice, false))
	private, err := w.s.CreateTask(aliceCtx, db.NewTask{ProjectID: w.project, ConnectionID: w.laptopConn,
		WorkspaceID: db.WorkspaceID(w.laptopConn, "repo", "/src/repo"), Title: "mine", Prompt: "p", Visibility: db.VisibilityPrivate})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.claim(as(w.blue, w.dave), private.ID)
	wantNotFound(t, "another member's private work", err)
	w.wantUnclaimed(t, "private", private.ID)
	if res, err := w.claim(as(w.blue, w.alice), private.ID); err != nil || !res.Changed {
		t.Fatalf("owner of private work: %+v, %v", res, err)
	}

	// A removed registration has no destination, even for its owner.
	desk := w.task(t, w.desktopConn)
	removeMachine(t, w.s, t.Context(), w.desktop)
	_, err = w.claim(as(w.blue, w.carol), desk.ID)
	wantDenied(t, "removed registration", err)
	w.wantUnclaimed(t, "removed registration", desk.ID)

	// A legacy claim (no start authorization) is unchanged and pins nothing.
	legacy := w.task(t, w.laptopConn)
	res, err := w.s.ClaimLaunch(context.Background(), claimTransition(legacy.ID), nil, false)
	if err != nil || !res.Changed {
		t.Fatalf("legacy claim %+v, %v", res, err)
	}
	if a, err := w.s.Attempt(context.Background(), legacy.ID, res.Attempt); err != nil || a.Identity != nil {
		t.Fatalf("legacy attempt identity %+v, %v", a.Identity, err)
	}
}

// Every checkpoint save rechecks the pinned identity: a revoked grant or a
// removed membership refuses the save and keeps the attempt where it was;
// a restored grant lets it continue. An access change holding the
// installation serializes with a concurrent save, which then sees it.
func caseStartAuthorizationCheckpoints(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	ctx := as(w.blue, w.dave)
	task := w.task(t, w.laptopConn)
	res, err := w.claim(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.PrepareAttempt(ctx, task.ID, res.Attempt, execution.Intent{RequestID: res.RequestID, ConnectionID: w.laptopConn, Project: "repo", Directory: "/src/repo", Title: "t", Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	// Background reconciliation carries no viewer: the stored identity decides.
	bg := context.Background()
	a, err := w.s.Attempt(bg, task.ID, res.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.AuthorizeAttempt(bg, a, grantAccess, true); err != nil {
		t.Fatalf("authorized attempt: %v", err)
	}
	if err := w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 1}, grantAccess, true); err != nil || a.Phase != "unconfirmed" {
		t.Fatalf("approval save: %v, phase %s", err, a.Phase)
	}

	mustScopes(t, w.e, func(r store.TeamScopes) error {
		_, err := r.DeleteConnectionGrant(bg, w.laptopConn, w.daveGrant)
		return err
	})
	revision := a.Revision
	wantDenied(t, "save after revocation", w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 2}, grantAccess, true))
	wantDenied(t, "authorize after revocation", w.s.AuthorizeAttempt(bg, a, grantAccess, true))
	if stored, err := w.s.Attempt(bg, task.ID, res.Attempt); err != nil || stored.Revision != revision || stored.Checkpoint.Version != 1 {
		t.Fatalf("refused save changed the attempt: %+v, %v", stored, err)
	}
	// Without teams the save is the legacy one.
	if err := w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 2}, nil, false); err != nil {
		t.Fatalf("legacy save: %v", err)
	}

	var grant store.ResourceGrant
	mustScopes(t, w.e, func(r store.TeamScopes) error {
		var err error
		grant, err = r.PutConnectionGrant(bg, store.ResourceGrant{TeamID: w.blue, ResourceID: w.laptopConn, GranteeUserID: &w.dave, GrantedBy: &w.alice}, teamsNow)
		return err
	})
	if err := w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 3}, grantAccess, true); err != nil {
		t.Fatalf("save after the grant returned: %v", err)
	}
	putMembership(t, w.s, w.blue, w.dave, store.TeamMember, store.MembershipRemoved)
	wantDenied(t, "save after membership removal", w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 4}, grantAccess, true))
	putMembership(t, w.s, w.blue, w.dave, store.TeamMember, store.MembershipActive)

	// Serialization: a revocation holding the installation commits before a
	// concurrent save, which then sees the grant gone.
	var once sync.Once
	saved := make(chan error, 1)
	if err := w.e.Write(bg, func(tx store.Tx) error {
		if _, err := tx.Access().InstallationForUpdate(bg); err != nil {
			return err
		}
		if _, err := tx.Scopes().DeleteConnectionGrant(bg, w.laptopConn, grant.ID); err != nil {
			return err
		}
		once.Do(func() {
			go func() {
				saved <- w.s.SaveCheckpoint(bg, &a, execution.Checkpoint{Version: 5}, grantAccess, true)
			}()
			time.Sleep(200 * time.Millisecond)
		})
		select {
		case err := <-saved:
			t.Errorf("save finished while the revocation held the installation: %v", err)
		default:
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-saved:
		wantDenied(t, "save racing a revocation", err)
	case <-time.After(15 * time.Second):
		t.Fatal("save never finished after the revocation committed")
	}
}

// Task reads under a Teams viewer carry the caller's start eligibility from
// its bound connection use; legacy reads carry none.
func caseStartAuthorizationEligibility(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	bg := context.Background()
	laptop, alt := w.task(t, w.laptopConn), w.task(t, w.altConn)
	planned, err := w.s.CreateTask(bg, db.NewTask{ProjectID: w.project, Title: "planned", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	dave := db.WithConnectionUse(as(w.blue, w.dave), grantAccess(w.blue, w.dave, false))
	want := map[int64]db.StartEligibility{
		laptop.ID:  {Allowed: true},
		alt.ID:     {Reason: db.StartDestinationUnavailable},
		planned.ID: {Reason: db.StartDestinationRequired},
	}
	for id, e := range want {
		got, err := w.s.GetTask(dave, id)
		if err != nil || got.StartEligibility == nil || *got.StartEligibility != e {
			t.Fatalf("task %d eligibility %+v, %v; want %+v", id, got.StartEligibility, err, e)
		}
	}
	tasks, err := w.s.ListTasks(dave, db.TaskFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if e, ok := want[task.ID]; ok && (task.StartEligibility == nil || *task.StartEligibility != e) {
			t.Fatalf("listed task %d eligibility %+v, want %+v", task.ID, task.StartEligibility, e)
		}
	}
	// A machine agent has no account to start as.
	agent := db.WithConnectionUse(db.WithWorkViewer(bg, db.WorkViewer{TeamID: w.blue}), grantAccess(w.blue, w.alice, false))
	if got, err := w.s.GetTask(agent, laptop.ID); err != nil || got.StartEligibility == nil || got.StartEligibility.Allowed {
		t.Fatalf("machine agent eligibility %+v, %v", got.StartEligibility, err)
	}
	if got, err := w.s.GetTask(bg, laptop.ID); err != nil || got.StartEligibility != nil {
		t.Fatalf("legacy read eligibility %+v, %v", got.StartEligibility, err)
	}
}

// A personal installation is implicit and unrestricted: a claim with start
// authorization on succeeds without a viewer and pins no identity.
func caseStartAuthorizationPersonal(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	const connection = dbtest.T3Connection
	p := mustProject(t, s, ctx, "personal")
	if _, err := s.RefreshWorkspaces(ctx, connection, []execution.WorkspaceInfo{{ID: "personal", WorkspaceRoot: "/w/personal"}}); err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, db.NewTask{ProjectID: p.ID, ConnectionID: connection, WorkspaceID: db.WorkspaceID(connection, "personal", "/w/personal"), Title: "t", Prompt: "p"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.ClaimLaunch(ctx, claimTransition(task.ID), nil, true)
	if err != nil || !res.Changed {
		t.Fatalf("personal claim %+v, %v", res, err)
	}
	a, err := s.Attempt(ctx, task.ID, res.Attempt)
	if err != nil || a.Identity != nil {
		t.Fatalf("personal attempt identity %+v, %v", a.Identity, err)
	}
	if err := s.AuthorizeAttempt(ctx, a, nil, true); err != nil {
		t.Fatalf("personal authorize: %v", err)
	}
}
