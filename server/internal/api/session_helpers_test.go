package api_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/t3"
)

type sessionRef struct {
	ConnectionID      int64  `json:"connectionId"`
	ExternalSessionID string `json:"externalSessionId"`
}

type agentTask struct {
	task
	OriginSession      *sessionRef `json:"originSession"`
	OriginSessionTitle *string     `json:"originSessionTitle"`
}

// t3Session is a T3 session reference body (originSession, sourceSession).
func (e *env) t3Session(id string) map[string]any {
	return map[string]any{"connectionId": e.store.ActiveID(db.LocalMachine, "t3"), "externalSessionId": id}
}

// isT3Session reports whether ref names T3 session id.
func (e *env) isT3Session(ref *sessionRef, id string) bool {
	return ref != nil && ref.ConnectionID == e.store.ActiveID(db.LocalMachine, "t3") && ref.ExternalSessionID == id
}

func (e *env) agentTask(projectID int64, title string, extra map[string]any, want int) agentTask {
	e.t.Helper()
	var out agentTask
	e.must("POST", "/api/tasks", e.taskBody(projectID, title, extra), want, &out)
	return out
}

func (e *env) getAgentTask(id int64) agentTask {
	e.t.Helper()
	var out agentTask
	e.must("GET", fmt.Sprintf("/api/tasks/%d", id), nil, 200, &out)
	return out
}

// launchSession launches an external (non-task) running thread in T3 only
// (not mirrored).
func launchSession(t *testing.T, e *env, project, title string) string {
	t.Helper()
	out, err := e.fake.LaunchThread(context.Background(), t3.LaunchInput{ProjectID: project, Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return out.ThreadID
}

// runningSession launches an external (non-task) thread that is running
// and mirrors it.
func runningSession(t *testing.T, e *env, project, title string) string {
	t.Helper()
	id := launchSession(t, e, project, title)
	if err := e.engine.Coordinator.RefreshScopedSession(context.Background(), execution.SessionRef{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalSessionID: id}); err != nil {
		t.Fatal(err)
	}
	return id
}

type claimedTask struct {
	Task    agentTask `json:"task"`
	Brief   string    `json:"brief"`
	Created bool      `json:"created"`
}

// createClaimed creates a task as session caller with claim: true.
func (e *env) createClaimed(caller string, body map[string]any, want int) claimedTask {
	e.t.Helper()
	body["claim"] = true
	var out claimedTask
	headers := map[string]string{"Stage-Caller-Session": fmt.Sprintf("%d:%s", e.store.ActiveID(db.LocalMachine, "t3"), caller)}
	if rec := raw(e.t, e.h, "POST", "/api/tasks", headers, body, &out); rec.Code != want {
		e.t.Fatalf("create and claim: %d %s", rec.Code, rec.Body)
	}
	return out
}
