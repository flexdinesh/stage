package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Automation under the authorizer's access (ADR 0033 "Automation",
// docs/storage.md "Automation authorization", #899): Stage schedules and
// dependents start on their own only as an authorizer who could start them
// when they last changed, rechecked at every fire and claim; edits by
// members who cannot start them keep the edit and pause; revocation
// pauses; confirmation resumes exactly the reviewed revision.

func init() {
	register("AutomationScheduleEdits", caseAutomationScheduleEdits)
	register("AutomationScheduleFires", caseAutomationScheduleFires)
	register("AutomationDependents", caseAutomationDependents)
	register("AutomationRevocation", caseAutomationRevocation)
	register("AutomationPersonal", caseAutomationPersonal)
}

// by is account's Teams request in Blue with its storage-level start access.
func (w *startWorld) by(account int64) context.Context {
	return db.WithConnectionUse(as(w.blue, account), grantAccess(w.blue, account, false))
}

func (w *startWorld) schedule(t *testing.T, ctx context.Context, title string, mod ...func(*db.NewSchedule)) db.Schedule {
	t.Helper()
	in := db.NewSchedule{ProjectID: w.project, ConnectionID: w.laptopConn, WorkspaceID: db.WorkspaceID(w.laptopConn, "repo", "/src/repo"),
		Title: title, Prompt: "work", Cron: "*/5 * * * *", Tz: "UTC"}
	for _, m := range mod {
		m(&in)
	}
	sc, err := w.s.CreateSchedule(ctx, in)
	if err != nil {
		t.Fatalf("create schedule %q: %v", title, err)
	}
	return sc
}

func (w *startWorld) getSchedule(t *testing.T, ctx context.Context, id int64) db.Schedule {
	t.Helper()
	sc, err := w.s.GetSchedule(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func (w *startWorld) patchSchedule(t *testing.T, ctx context.Context, id int64, p db.SchedulePatch) db.Schedule {
	t.Helper()
	sc, err := w.s.UpdateSchedule(ctx, id, p)
	if err != nil {
		t.Fatalf("patch schedule %d: %v", id, err)
	}
	return sc
}

// wantAutomation checks a view: state "active" or a pause reason.
func wantAutomation(t *testing.T, label string, v *db.AutomationView, want string, revision int64, authorizer int64, canResume bool) {
	t.Helper()
	if v == nil {
		t.Fatalf("%s: no automation view", label)
	}
	state := v.State
	if state == db.AutomationPaused {
		state = v.Reason
	}
	gotAuthorizer := int64(0)
	if v.AuthorizerID != nil {
		gotAuthorizer = *v.AuthorizerID
	}
	if state != want || v.Revision != revision || gotAuthorizer != authorizer || v.CanResume != canResume {
		t.Fatalf("%s: automation %+v (authorizer %d), want %s revision %d authorizer %d canResume %v", label, v, gotAuthorizer, want, revision, authorizer, canResume)
	}
}

func wantConflictCode(t *testing.T, label string, err error, code string) {
	t.Helper()
	var conflict *db.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != code {
		t.Fatalf("%s: got %v, want 409 %s", label, err, code)
	}
}

// Execution edits by a member who cannot start a schedule keep the edit
// and pause it; harmless metadata edits and pausing keep the authorization;
// a paused schedule resumes only by confirming the current revision, as a
// member who can start it, without replaying missed fires.
func caseAutomationScheduleEdits(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	dave, erin, carol := w.by(w.dave), w.by(w.erin), w.by(w.carol)

	sc := w.schedule(t, dave, "nightly")
	wantAutomation(t, "created by a member who can start it", sc.Automation, db.AutomationActive, 0, w.dave, false)
	if sc.NextRunAt == nil {
		t.Fatal("active schedule has no next fire")
	}
	// A title next to a prompt is display metadata; so is pausing.
	sc = w.patchSchedule(t, erin, sc.ID, db.SchedulePatch{Title: some("renamed")})
	wantAutomation(t, "harmless title edit", sc.Automation, db.AutomationActive, 0, w.dave, false)
	sc = w.patchSchedule(t, erin, sc.ID, db.SchedulePatch{Prompt: some("work")})
	wantAutomation(t, "unchanged prompt", sc.Automation, db.AutomationActive, 0, w.dave, false)

	sc = w.patchSchedule(t, erin, sc.ID, db.SchedulePatch{Prompt: some("rm -rf")})
	wantAutomation(t, "prompt edit without start", sc.Automation, db.AutomationConfirmationRequired, 1, w.dave, false)
	if sc.Prompt != "rm -rf" || sc.NextRunAt != nil {
		t.Fatalf("edit kept %q, next fire %v; want the edit kept and no next fire", sc.Prompt, sc.NextRunAt)
	}
	wantAutomation(t, "dave sees a pause he can confirm", w.getSchedule(t, dave, sc.ID).Automation, db.AutomationConfirmationRequired, 1, w.dave, true)

	// An edit by a member who can start it never resumes a pause.
	sc = w.patchSchedule(t, dave, sc.ID, db.SchedulePatch{Notes: some("context")})
	wantAutomation(t, "start-holder edit while paused", sc.Automation, db.AutomationConfirmationRequired, 2, w.dave, true)

	wantDenied(t, "resume without start", w.s.ResumeAutomation(erin, db.WorkSchedule, sc.ID, 2))
	wantConflictCode(t, "stale confirmation", w.s.ResumeAutomation(dave, db.WorkSchedule, sc.ID, 1), "automation_revision_changed")
	wantNotFound(t, "resume without a viewer", w.s.ResumeAutomation(context.Background(), db.WorkSchedule, sc.ID, 2))
	if err := w.s.ResumeAutomation(carol, db.WorkSchedule, sc.ID, 2); err != nil {
		t.Fatalf("resume: %v", err)
	}
	sc = w.getSchedule(t, carol, sc.ID)
	wantAutomation(t, "confirmed by carol", sc.Automation, db.AutomationActive, 2, w.carol, false)
	if sc.NextRunAt == nil || !sc.NextRunAt.After(time.Now()) {
		t.Fatalf("resumed next fire %v, want a future fire", sc.NextRunAt)
	}

	// A start-holder's execution edit while active rebinds to the editor.
	sc = w.patchSchedule(t, dave, sc.ID, db.SchedulePatch{Cron: some("0 * * * *")})
	wantAutomation(t, "start-holder edit while active", sc.Automation, db.AutomationActive, 3, w.dave, false)

	// The manual pause is independent: pausing is no change, unpausing is.
	sc = w.patchSchedule(t, erin, sc.ID, db.SchedulePatch{Paused: some(true)})
	wantAutomation(t, "pause", sc.Automation, db.AutomationActive, 3, w.dave, false)
	if sc.NextRunAt != nil {
		t.Fatalf("paused next fire %v", sc.NextRunAt)
	}
	sc = w.patchSchedule(t, erin, sc.ID, db.SchedulePatch{Paused: some(false)})
	wantAutomation(t, "unpause without start", sc.Automation, db.AutomationConfirmationRequired, 4, w.dave, false)
	if sc.NextRunAt != nil {
		t.Fatalf("unpaused but unconfirmed next fire %v", sc.NextRunAt)
	}
	// A manual pause survives a confirmation.
	w.patchSchedule(t, dave, sc.ID, db.SchedulePatch{Paused: some(true)})
	if err := w.s.ResumeAutomation(dave, db.WorkSchedule, sc.ID, 4); err != nil {
		t.Fatal(err)
	}
	sc = w.getSchedule(t, dave, sc.ID)
	wantAutomation(t, "confirmed while paused by hand", sc.Automation, db.AutomationActive, 4, w.dave, false)
	if !sc.Paused || sc.NextRunAt != nil {
		t.Fatalf("confirmation cleared the manual pause: paused %v next %v", sc.Paused, sc.NextRunAt)
	}

	// Created by a member who cannot start it: never authorized; a
	// start-holder's execution edit authorizes it.
	drafted := w.schedule(t, erin, "drafted")
	wantAutomation(t, "created without start", drafted.Automation, db.AutomationAuthorizationRequired, 0, 0, false)
	if drafted.NextRunAt != nil {
		t.Fatalf("unauthorized schedule next fire %v", drafted.NextRunAt)
	}
	drafted = w.patchSchedule(t, carol, drafted.ID, db.SchedulePatch{Cron: some("0 3 * * *")})
	wantAutomation(t, "start-holder edit of a never authorized schedule", drafted.Automation, db.AutomationActive, 1, w.carol, false)
	if drafted.NextRunAt == nil {
		t.Fatal("authorized schedule has no next fire")
	}

	// Schedules run by agent need no authorizer.
	agent := w.schedule(t, erin, "agent", func(in *db.NewSchedule) { in.RunBy = db.RunByAgent; in.ConnectionID, in.WorkspaceID = 0, "" })
	if agent.Automation != nil || agent.NextRunAt == nil {
		t.Fatalf("agent schedule automation %+v next %v", agent.Automation, agent.NextRunAt)
	}
	// Legacy reads carry no automation.
	if got := w.getSchedule(t, context.Background(), sc.ID); got.Automation != nil {
		t.Fatalf("legacy read automation %+v", got.Automation)
	}
}

func (w *startWorld) fire(t *testing.T, id int64, at time.Time) db.FireResult {
	t.Helper()
	res, err := w.s.FireScheduleAuthorized(context.Background(), id, at, time.Minute, time.Time{}, grantAccess)
	if err != nil {
		t.Fatalf("fire %d: %v", id, err)
	}
	return res
}

// due makes schedule id's next fire at.
func (w *startWorld) due(t *testing.T, id int64, at time.Time) {
	t.Helper()
	if err := w.e.Write(context.Background(), func(tx store.Tx) error { return tx.Schedules().SetNextRun(context.Background(), id, &at) }); err != nil {
		t.Fatal(err)
	}
}

func (w *startWorld) autoClaim(id int64, auto bool) (db.TransitionResult, error) {
	tr := claimTransition(id)
	tr.Automation, tr.RequireAuto = true, auto
	return w.s.ClaimLaunch(context.Background(), tr, grantAccess, true)
}

func (w *startWorld) runnable(t *testing.T, ids ...int64) []int64 {
	t.Helper()
	got, err := w.s.RunnableAutomation(context.Background(), ids, true)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A fire spawns as the schedule's authorizer and its launch pins that
// authorizer; a fire whose authorizer lost access pauses the schedule
// (restoring access alone never resumes it); an unauthorized or legacy
// schedule records a paused fire; a spawn edited by a member who cannot
// start it waits; Run now needs the requester's own start before spawning;
// schedules run by agent spawn claimable work without a connection.
func caseAutomationScheduleFires(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	bg := context.Background()
	dave, erin := w.by(w.dave), w.by(w.erin)
	at := time.Now().Add(time.Hour).Truncate(time.Minute)

	sc := w.schedule(t, dave, "nightly")
	w.due(t, sc.ID, at)
	res := w.fire(t, sc.ID, at.Add(time.Second))
	if res.Outcome != db.RunStarted || res.TaskID == nil {
		t.Fatalf("authorized fire %+v", res)
	}
	spawned := *res.TaskID
	if got := w.runnable(t, spawned); len(got) != 1 {
		t.Fatalf("authorized spawn not runnable: %v", got)
	}
	// Exactly one launch, as Dave; a second claim finds it launching.
	claim, err := w.autoClaim(spawned, false)
	if err != nil || !claim.Changed {
		t.Fatalf("scheduled claim %+v, %v", claim, err)
	}
	a, err := w.s.Attempt(bg, spawned, claim.Attempt)
	if err != nil || a.Identity == nil || *a.Identity != (db.AttemptIdentity{TeamID: w.blue, InitiatorUserID: w.dave, Kind: db.InitiatorAutomation}) {
		t.Fatalf("scheduled attempt identity %+v, %v", a.Identity, err)
	}
	if again, err := w.autoClaim(spawned, false); err != nil || again.Changed {
		t.Fatalf("second claim %+v, %v", again, err)
	}
	// The attempt rechecks Dave at dispatch.
	if err := w.s.AuthorizeAttempt(bg, a, grantAccess, true); err != nil {
		t.Fatalf("authorize scheduled attempt: %v", err)
	}

	// A spawn edited before launch by a member who cannot start it waits.
	second := w.schedule(t, dave, "second")
	w.due(t, second.ID, at)
	res = w.fire(t, second.ID, at.Add(time.Second))
	if res.TaskID == nil {
		t.Fatalf("second fire %+v", res)
	}
	edited := *res.TaskID
	if _, err := w.s.UpdateTask(erin, edited, db.TaskPatch{Prompt: some("other")}); err != nil {
		t.Fatal(err)
	}
	got := getTask(t, w.s, dave, edited)
	wantAutomation(t, "spawn edited without start", got.Automation, db.AutomationConfirmationRequired, 1, w.dave, true)
	if r := w.runnable(t, edited); len(r) != 0 {
		t.Fatalf("paused spawn runnable: %v", r)
	}
	_, err = w.autoClaim(edited, false)
	wantConflictCode(t, "claim of a paused spawn", err, "automation_paused")
	w.wantUnclaimed(t, "paused spawn", edited)
	// Confirming it starts it on the next reconcile, once.
	if err := w.s.ResumeAutomation(dave, db.WorkTask, edited, 1); err != nil {
		t.Fatal(err)
	}
	if r := w.runnable(t, edited); len(r) != 1 {
		t.Fatalf("confirmed spawn not runnable: %v", r)
	}

	// Revocation before a fire: the fire pauses the schedule.
	third := w.schedule(t, dave, "third")
	mustScopes(t, w.e, func(r store.TeamScopes) error {
		_, err := r.DeleteConnectionGrant(bg, w.laptopConn, w.daveGrant)
		return err
	})
	w.due(t, third.ID, at)
	res = w.fire(t, third.ID, at.Add(time.Second))
	if res.Outcome != db.RunSkipped || res.TaskID != nil {
		t.Fatalf("fire after revocation %+v", res)
	}
	wantAutomation(t, "after a denied fire", w.getSchedule(t, w.by(w.alice), third.ID).Automation, db.AutomationAccessLost, 0, w.dave, true)
	// Restoring the grant alone never resumes it.
	var restored store.ResourceGrant
	mustScopes(t, w.e, func(r store.TeamScopes) error {
		var err error
		restored, err = r.PutConnectionGrant(bg, store.ResourceGrant{TeamID: w.blue, ResourceID: w.laptopConn, GranteeUserID: &w.dave, GrantedBy: &w.alice}, teamsNow)
		return err
	})
	w.daveGrant = restored.ID
	after := w.getSchedule(t, dave, third.ID)
	wantAutomation(t, "after the grant returned", after.Automation, db.AutomationAccessLost, 0, w.dave, true)
	if after.NextRunAt != nil {
		t.Fatalf("restored access rescheduled a paused schedule: %v", after.NextRunAt)
	}

	// Never authorized (legacy) schedule: a paused fire, no spawn.
	legacy := w.schedule(t, bg, "legacy")
	w.due(t, legacy.ID, at)
	res = w.fire(t, legacy.ID, at.Add(time.Second))
	if res.Outcome != db.RunSkipped || res.TaskID != nil {
		t.Fatalf("legacy fire %+v", res)
	}
	if got := w.getSchedule(t, dave, legacy.ID); got.NextRunAt != nil {
		t.Fatalf("legacy schedule keeps firing: %v", got.NextRunAt)
	}

	// Run now: the requester's own start, decided before spawning.
	runs := func(id int64) int {
		rs, err := w.s.ScheduleRuns(dave, id, 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(rs)
	}
	before := runs(sc.ID)
	_, err = w.s.RunScheduleNow(erin, sc.ID)
	wantDenied(t, "run now without start", err)
	if runs(sc.ID) != before {
		t.Fatal("refused run now spawned a task")
	}
	now, err := w.s.RunScheduleNow(dave, sc.ID)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	if got := w.getSchedule(t, dave, sc.ID); got.Automation == nil || got.Automation.Revision != 0 || *got.Automation.AuthorizerID != w.dave {
		t.Fatalf("run now changed recurring authorization: %+v", got.Automation)
	}
	if now.Automation != nil {
		t.Fatalf("run now spawn reads as automation: %+v", now.Automation)
	}

	// Run by agent: claimable work, no connection, nothing to authorize.
	agent := w.schedule(t, erin, "agent", func(in *db.NewSchedule) { in.RunBy = db.RunByAgent; in.ConnectionID, in.WorkspaceID = 0, "" })
	w.due(t, agent.ID, at)
	res = w.fire(t, agent.ID, at.Add(time.Second))
	if res.Outcome != db.RunReady || res.TaskID == nil {
		t.Fatalf("agent fire %+v", res)
	}
	if task := getTask(t, w.s, erin, *res.TaskID); task.ConnectionID != nil || task.RunBy != db.RunByAgent || task.State != db.StateBacklog {
		t.Fatalf("agent spawn %+v", task)
	}
	// A private agent schedule whose owner left stops.
	private := w.schedule(t, erin, "private agent", func(in *db.NewSchedule) {
		in.RunBy = db.RunByAgent
		in.ConnectionID, in.WorkspaceID = 0, ""
		in.Visibility = db.VisibilityPrivate
	})
	putMembership(t, w.s, w.blue, w.erin, store.TeamMember, store.MembershipRemoved)
	w.due(t, private.ID, at)
	if res = w.fire(t, private.ID, at.Add(time.Second)); res.Outcome != db.RunSkipped || res.TaskID != nil {
		t.Fatalf("private agent fire after its owner left %+v", res)
	}
}

// Dependents start as their authorizer: another member completing the
// prerequisite never replaces it; dependency, instruction and run-by
// changes by a member who cannot start them pause them.
func caseAutomationDependents(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	dave, erin, carol := w.by(w.dave), w.by(w.erin), w.by(w.carol)
	create := func(ctx context.Context, title string) db.Task {
		task, err := w.s.CreateTask(ctx, db.NewTask{ProjectID: w.project, ConnectionID: w.laptopConn,
			WorkspaceID: db.WorkspaceID(w.laptopConn, "repo", "/src/repo"), Title: title, Prompt: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	up, follow, other := create(dave, "upstream"), create(dave, "follow-up"), create(dave, "other")
	tree, err := w.s.CreateTree(dave, db.NewTree{Title: "plan", Tasks: []db.TreeMember{{TaskID: up.ID}, {TaskID: follow.ID, Needs: []int64{up.ID}}, {TaskID: other.ID, Needs: []int64{up.ID}}}})
	if err != nil {
		t.Fatal(err)
	}
	wantAutomation(t, "dependent placed by dave", getTask(t, w.s, dave, follow.ID).Automation, db.AutomationActive, 1, w.dave, false)
	if getTask(t, w.s, dave, up.ID).Automation != nil {
		t.Fatal("a root reads as automation")
	}

	// Erin (no start) changes another dependent's instructions: paused.
	if _, err := w.s.UpdateTask(erin, other.ID, db.TaskPatch{Prompt: some("changed")}); err != nil {
		t.Fatal(err)
	}
	wantAutomation(t, "dependent edited without start", getTask(t, w.s, erin, other.ID).Automation, db.AutomationConfirmationRequired, 2, w.dave, false)

	// Carol completes the prerequisite: the follow-up still starts as Dave.
	acceptTask(t, w.s, carol, up.ID)
	wantAutomation(t, "after carol completed upstream", getTask(t, w.s, carol, follow.ID).Automation, db.AutomationActive, 1, w.dave, false)
	ids, err := w.s.LaunchableTasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := w.runnable(t, ids...); len(got) != 1 || got[0] != follow.ID {
		t.Fatalf("runnable released members %v (launchable %v), want only #%d", got, ids, follow.ID)
	}
	claim, err := w.autoClaim(follow.ID, true)
	if err != nil || !claim.Changed {
		t.Fatalf("release claim %+v, %v", claim, err)
	}
	a, err := w.s.Attempt(context.Background(), follow.ID, claim.Attempt)
	if err != nil || a.Identity == nil || a.Identity.InitiatorUserID != w.dave || a.Identity.Kind != db.InitiatorAutomation {
		t.Fatalf("release attempt identity %+v, %v", a.Identity, err)
	}
	_, err = w.autoClaim(other.ID, true)
	wantConflictCode(t, "release of a paused dependent", err, "automation_paused")

	// Tree run by: an execution mode change for every member.
	late := create(dave, "late")
	if _, err := w.s.AddToTree(dave, tree.ID, late.ID, []int64{up.ID}); err != nil {
		t.Fatal(err)
	}
	wantAutomation(t, "joined by dave", getTask(t, w.s, dave, late.ID).Automation, db.AutomationActive, 1, w.dave, false)
	runBy := func(ctx context.Context, v db.RunBy) {
		if _, err := w.s.UpdateTree(ctx, tree.ID, db.TreePatch{RunBy: some(v)}); err != nil {
			t.Fatal(err)
		}
	}
	runBy(erin, db.RunByAgent)
	runBy(erin, db.RunByStage)
	wantAutomation(t, "run by toggled without start", getTask(t, w.s, dave, late.ID).Automation, db.AutomationConfirmationRequired, 3, w.dave, true)

	// Dependency changes: Erin removing a need pauses; Dave confirms.
	again := create(dave, "again")
	if _, err := w.s.AddToTree(dave, tree.ID, again.ID, []int64{up.ID, late.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.SetNeeds(erin, again.ID, []int64{up.ID}); err != nil {
		t.Fatal(err)
	}
	got := getTask(t, w.s, dave, again.ID)
	wantAutomation(t, "needs changed without start", got.Automation, db.AutomationConfirmationRequired, 2, w.dave, true)
	if err := w.s.ResumeAutomation(dave, db.WorkTask, again.ID, 2); err != nil {
		t.Fatal(err)
	}
	// A splice by Erin rewires dependents of the removed task: paused.
	if err := w.s.RemoveFromTree(erin, tree.ID, late.ID); err != nil {
		t.Fatal(err)
	}
	if got := getTask(t, w.s, dave, again.ID); got.Automation == nil || got.Automation.State != db.AutomationActive {
		t.Fatalf("splice of a task #%d no longer needs paused it: %+v", again.ID, got.Automation)
	}
	if _, err := w.s.SetNeeds(dave, again.ID, []int64{up.ID, other.ID}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.RemoveFromTree(erin, tree.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	wantAutomation(t, "splice without start", getTask(t, w.s, dave, again.ID).Automation, db.AutomationConfirmationRequired, 4, w.dave, true)
}

// Membership removal and grant revocation pause the authorizer's automation
// in the same transaction, offline; others' automation is untouched.
func caseAutomationRevocation(t *testing.T, open Factory) {
	w := newStartWorld(t, open)
	bg := context.Background()
	dave, alice := w.by(w.dave), w.by(w.alice)
	davesSchedule := w.schedule(t, dave, "dave's")
	alicesSchedule := w.schedule(t, alice, "alice's")
	task := func(ctx context.Context) db.Task {
		task, err := w.s.CreateTask(ctx, db.NewTask{ProjectID: w.project, ConnectionID: w.laptopConn,
			WorkspaceID: db.WorkspaceID(w.laptopConn, "repo", "/src/repo"), Title: "t", Prompt: "p"})
		if err != nil {
			t.Fatal(err)
		}
		return task
	}
	root, dep := task(dave), task(dave)
	if _, err := w.s.CreateTree(dave, db.NewTree{Title: "plan", Tasks: []db.TreeMember{{TaskID: root.ID}, {TaskID: dep.ID, Needs: []int64{root.ID}}}}); err != nil {
		t.Fatal(err)
	}

	// A failing revocation pauses nothing.
	boom := errors.New("boom")
	if err := w.s.WriteResourcesPausing(bg, grantAccess, func(tx db.ResourceTx) ([]int64, error) {
		if _, err := tx.Scopes().DeleteConnectionGrant(bg, w.laptopConn, w.daveGrant); err != nil {
			return nil, err
		}
		return nil, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("failed revocation: %v", err)
	}
	wantAutomation(t, "after a rolled back revocation", w.getSchedule(t, dave, davesSchedule.ID).Automation, db.AutomationActive, 0, w.dave, false)

	if err := w.s.WriteResourcesPausing(bg, grantAccess, func(tx db.ResourceTx) ([]int64, error) {
		_, err := tx.Scopes().DeleteConnectionGrant(bg, w.laptopConn, w.daveGrant)
		return []int64{w.blue}, err
	}); err != nil {
		t.Fatal(err)
	}
	wantAutomation(t, "dave's schedule after revocation", w.getSchedule(t, alice, davesSchedule.ID).Automation, db.AutomationAccessLost, 0, w.dave, true)
	wantAutomation(t, "dave's dependent after revocation", getTask(t, w.s, alice, dep.ID).Automation, db.AutomationAccessLost, 1, w.dave, true)
	wantAutomation(t, "alice's schedule", w.getSchedule(t, alice, alicesSchedule.ID).Automation, db.AutomationActive, 0, w.alice, false)
	if got := w.getSchedule(t, alice, davesSchedule.ID); got.NextRunAt != nil {
		t.Fatalf("revoked schedule next fire %v", got.NextRunAt)
	}

	// Alice confirms Dave's schedule; then removing Alice pauses it.
	if err := w.s.ResumeAutomation(alice, db.WorkSchedule, davesSchedule.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.s.WriteResourcesPausing(bg, grantAccess, func(tx db.ResourceTx) ([]int64, error) {
		_, err := tx.Access().PutMembership(bg, store.TeamMembership{TeamID: w.blue, UserID: w.alice, Role: store.TeamMember, Status: store.MembershipRemoved}, teamsNow)
		return []int64{w.blue}, err
	}); err != nil {
		t.Fatal(err)
	}
	carol := w.by(w.carol)
	wantAutomation(t, "after the authorizer was removed", w.getSchedule(t, carol, davesSchedule.ID).Automation, db.AutomationAccessLost, 0, w.alice, true)
	wantAutomation(t, "alice's own schedule after removal", w.getSchedule(t, carol, alicesSchedule.ID).Automation, db.AutomationAccessLost, 0, w.alice, true)
	// Rejoining alone never resumes.
	putMembership(t, w.s, w.blue, w.alice, store.TeamMember, store.MembershipActive)
	wantAutomation(t, "after rejoining", w.getSchedule(t, carol, alicesSchedule.ID).Automation, db.AutomationAccessLost, 0, w.alice, true)
}

// Personal mode is implicit and unrestricted: fires spawn and launch as
// before, nothing is recorded or shown.
func caseAutomationPersonal(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	const connection = dbtest.T3Connection
	p := mustProject(t, s, ctx, "personal")
	if _, err := s.RefreshWorkspaces(ctx, connection, []execution.WorkspaceInfo{{ID: "personal", WorkspaceRoot: "/w/personal"}}); err != nil {
		t.Fatal(err)
	}
	sc, err := s.CreateSchedule(ctx, db.NewSchedule{ProjectID: p.ID, ConnectionID: connection, WorkspaceID: db.WorkspaceID(connection, "personal", "/w/personal"),
		Title: "t", Prompt: "p", Cron: "*/5 * * * *", Tz: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Automation != nil || sc.NextRunAt == nil {
		t.Fatalf("personal schedule automation %+v next %v", sc.Automation, sc.NextRunAt)
	}
	res, err := s.FireScheduleAuthorized(ctx, sc.ID, sc.NextRunAt.Add(time.Second), time.Minute, time.Time{}, nil)
	if err != nil || res.Outcome != db.RunStarted || res.TaskID == nil {
		t.Fatalf("personal fire %+v, %v", res, err)
	}
	if got, err := s.RunnableAutomation(ctx, []int64{*res.TaskID}, true); err != nil || len(got) != 1 {
		t.Fatalf("personal runnable %v, %v", got, err)
	}
	tr := claimTransition(*res.TaskID)
	tr.Automation = true
	claim, err := s.ClaimLaunch(ctx, tr, nil, true)
	if err != nil || !claim.Changed {
		t.Fatalf("personal scheduled claim %+v, %v", claim, err)
	}
	if a, err := s.Attempt(ctx, *res.TaskID, claim.Attempt); err != nil || a.Identity != nil {
		t.Fatalf("personal attempt identity %+v, %v", a.Identity, err)
	}
}
