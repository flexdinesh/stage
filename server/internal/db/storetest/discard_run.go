package storetest

import (
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("DiscardRunStates", caseDiscardRunStates)
	register("DiscardRunHoldsTask", caseDiscardRunHoldsTask)
	register("DiscardRunUnfollowsSession", caseDiscardRunUnfollowsSession)
	register("DiscardRunRefusals", caseDiscardRunRefusals)
}

func discard(attempt int) db.DiscardRunInput { return db.DiscardRunInput{Attempt: attempt} }

// caseDiscardRunStates: every state with a run moves to backlog, held, with
// no current session, an event naming what happened and the attempt kept.
func caseDiscardRunStates(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-discard")
	for _, state := range []db.TaskState{db.StateDone, db.StateFailed, db.StateInterrupted, db.StateCancelled, db.StateRunning, db.StateNeedsInput} {
		task := mustTask(t, s, ctx, p.ID, string(state), nil)
		launch(t, s, ctx, task.ID, "session-"+string(state), state)
		r, err := s.DiscardRun(ctx, task.ID, discard(1), state == db.StateRunning)
		if err != nil {
			t.Fatalf("%s: %v", state, err)
		}
		got := r.Task
		if r.Replayed || r.Change == nil || got.State != db.StateBacklog || got.RunDiscardedAt == nil || got.Session != nil || got.LaunchAttempt != 1 || got.Deletable {
			t.Fatalf("%s: %+v replayed %v change %v", state, got, r.Replayed, r.Change)
		}
		events, err := s.TaskEvents(ctx, task.ID)
		if err != nil {
			t.Fatal(err)
		}
		last := events[len(events)-1].Detail
		want := "run discarded by you; back to backlog"
		switch state {
		case db.StateRunning:
			want += "; session stopped"
		case db.StateNeedsInput:
			want += "; session left running"
		}
		if last != want {
			t.Fatalf("%s: event %q, want %q", state, last, want)
		}
		sessions, err := s.TaskSessions(ctx, task.ID)
		if err != nil || len(sessions) != 1 || sessions[0].Current || sessions[0].Session.ExternalSessionID != "session-"+string(state) {
			t.Fatalf("%s: sessions %+v %v", state, sessions, err)
		}
		// A repeat for the same attempt replays.
		again, err := s.DiscardRun(ctx, task.ID, discard(1), false)
		if err != nil || !again.Replayed || again.Change != nil {
			t.Fatalf("%s: replay %+v %v", state, again, err)
		}
	}

	// The prompt for the next run.
	task := mustTask(t, s, ctx, p.ID, "prompted", nil)
	launch(t, s, ctx, task.ID, "session-prompted", db.StateDone)
	prompt := "Try again, smaller."
	r, err := s.DiscardRun(ctx, task.ID, db.DiscardRunInput{Attempt: 1, Prompt: &prompt}, false)
	if err != nil || r.Task.Prompt != prompt {
		t.Fatalf("prompt: %q %v", r.Task.Prompt, err)
	}
}

// caseDiscardRunHoldsTask: a discarded task is held: Stage launches none of
// it in a tree run by Stage, it never reads ready, and Start clears it.
func caseDiscardRunHoldsTask(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-discard-hold")
	need := mustTask(t, s, ctx, p.ID, "need", nil)
	member := mustTask(t, s, ctx, p.ID, "member", nil)
	mustTree(t, s, ctx, "By Stage", db.RunByStage, db.TreeMember{TaskID: need.ID}, db.TreeMember{TaskID: member.ID, Needs: []int64{need.ID}})
	launch(t, s, ctx, need.ID, "need-session", db.StateDone)
	acceptTask(t, s, ctx, need.ID)
	launch(t, s, ctx, member.ID, "member-session", db.StateDone)
	if _, err := s.DiscardRun(ctx, member.ID, discard(1), false); err != nil {
		t.Fatal(err)
	}
	launchable, err := s.LaunchableForConnection(ctx, 0)
	if err != nil || slices.Contains(launchable, member.ID) {
		t.Fatalf("held member launchable: %v %v", launchable, err)
	}
	got, err := s.GetTask(ctx, member.ID)
	if err != nil || got.Readiness != nil {
		t.Fatalf("held member readiness %v %v", got.Readiness, err)
	}

	// Run by agent: no ready, standalone or member.
	solo := mustTask(t, s, ctx, p.ID, "solo", nil)
	if _, err := s.UpdateTask(ctx, solo.ID, db.TaskPatch{RunBy: db.Optional[db.RunBy]{Set: true, V: db.RunByAgent}}); err != nil {
		t.Fatal(err)
	}
	launch(t, s, ctx, solo.ID, "solo-session", db.StateFailed)
	if _, err := s.DiscardRun(ctx, solo.ID, discard(1), false); err != nil {
		t.Fatal(err)
	}
	ready, err := s.ReadyTasks(ctx, db.ReadyFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ready {
		if r.ID == solo.ID || r.ID == member.ID {
			t.Fatalf("held task %d reads ready", r.ID)
		}
	}

	// Start (a new attempt) clears the hold.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: member.ID, From: []db.TaskState{db.StateBacklog}, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetTask(ctx, member.ID); err != nil || got.RunDiscardedAt != nil || got.LaunchAttempt != 2 {
		t.Fatalf("after start: %v attempt %d %v", got.RunDiscardedAt, got.LaunchAttempt, err)
	}
}

// caseDiscardRunUnfollowsSession: the discarded attempt's session moves
// nothing: its observations are ignored, and a report from it (after the
// discard, or while a newer attempt runs) is kept in the journal only.
func caseDiscardRunUnfollowsSession(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-discard-follow")
	task := mustTask(t, s, ctx, p.ID, "discarded", nil)
	launch(t, s, ctx, task.ID, "old-session", db.StateNeedsInput)
	if _, err := s.DiscardRun(ctx, task.ID, discard(1), false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TaskBySession(ctx, session("old-session")); err == nil {
		t.Fatal("the discarded session still owns the task")
	}
	old := session("old-session")
	res, err := s.ReportTask(asAgent(ctx, &old), task.ID, done("Finished after all.", "late-1"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Superseded || res.Task.State != db.StateBacklog || res.Task.AcceptanceID != nil || res.Task.AgentRun != nil {
		t.Fatalf("late report moved the task: %+v", res)
	}
	page, err := s.ReadJournal(ctx, db.JournalOwner{TaskID: &task.ID}, db.JournalQuery{Kind: "notes"})
	if err != nil || len(page.Entries) != 1 || !strings.Contains(page.Entries[0].Text, "Report from attempt 1") || !strings.Contains(page.Entries[0].Text, "Finished after all.") {
		t.Fatalf("note %+v %v", page.Entries, err)
	}
	// A retry replays the note.
	if res, err = s.ReportTask(asAgent(ctx, &old), task.ID, done("Finished after all.", "late-1")); err != nil || !res.Superseded {
		t.Fatalf("retry %+v %v", res, err)
	}

	// Attempt 2 runs; attempt 1's session cannot take it over.
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: task.ID, To: db.StateRunning, Session: &db.SessionRef{ConnectionID: s.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: "new-session"}}); err != nil {
		t.Fatal(err)
	}
	res, err = s.ReportTask(asAgent(ctx, &old), task.ID, db.ReportInput{State: db.StateFailed, Reason: "gave up", RequestID: "late-2"})
	if err != nil || !res.Superseded || res.Task.State != db.StateRunning || res.Task.Session == nil || res.Task.Session.ExternalSessionID != "new-session" || res.Task.AgentRun != nil {
		t.Fatalf("old session took attempt 2 over: %+v %v", res.Task, err)
	}
}

// caseDiscardRunRefusals: no run, a launch not confirmed, a completed or
// claimed task, and another attempt are refused.
func caseDiscardRunRefusals(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p := mustProject(t, s, ctx, "proj-discard-refuse")
	backlog := mustTask(t, s, ctx, p.ID, "backlog", nil)
	_, err := s.DiscardRun(ctx, backlog.ID, discard(1), false)
	wantConflict(t, err, "not task")
	_, err = s.DiscardRun(ctx, backlog.ID, db.DiscardRunInput{}, false)
	wantConflict(t, err, "no run to discard")
	if _, err := s.DiscardRun(ctx, backlog.ID, db.DiscardRunInput{Attempt: -1}, false); err == nil {
		t.Fatal("negative attempt accepted")
	}

	launching := mustTask(t, s, ctx, p.ID, "launching", nil)
	if _, err := s.TransitionTask(ctx, db.Transition{TaskID: launching.ID, To: db.StateLaunching, BeginAttempt: true}); err != nil {
		t.Fatal(err)
	}
	_, err = s.DiscardRun(ctx, launching.ID, discard(1), false)
	wantConflict(t, err, "launch is not confirmed")

	completed := mustTask(t, s, ctx, p.ID, "completed", nil)
	launch(t, s, ctx, completed.ID, "completed-session", db.StateDone)
	acceptTask(t, s, ctx, completed.ID)
	_, err = s.DiscardRun(ctx, completed.ID, discard(1), false)
	wantConflict(t, err, "is completed")

	claimed := mustTask(t, s, ctx, p.ID, "claimed", nil)
	launch(t, s, ctx, claimed.ID, "claimed-session", db.StateFailed)
	mustClaim(t, s, asAgent(ctx, nil), claimed.ID)
	_, err = s.DiscardRun(ctx, claimed.ID, discard(1), false)
	wantConflict(t, err, "Release it instead")

	stale := mustTask(t, s, ctx, p.ID, "stale", nil)
	launch(t, s, ctx, stale.ID, "stale-session", db.StateDone)
	_, err = s.DiscardRun(ctx, stale.ID, discard(2), false)
	wantConflict(t, err, "not task")
	empty := ""
	if _, err := s.DiscardRun(ctx, stale.ID, db.DiscardRunInput{Attempt: 1, Prompt: &empty}, false); err == nil {
		t.Fatal("empty prompt accepted")
	}
}
