package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
)

type reviewTask struct {
	ID              int64   `json:"id"`
	State           string  `json:"state"`
	TreeID          *int64  `json:"treeId"`
	AcceptanceID    *int64  `json:"acceptanceId"`
	Review          *string `json:"review"`
	EffectiveReview string  `json:"effectiveReview"`
}

// Review policy over HTTP (ADR 0026): a tree and a task carry review; an
// agent's done report on a task whose review is required leaves it done and
// says so, and the claim brief warns first.
func TestReviewPolicy(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/review")
	root := e.task(p.ID, "Root", map[string]any{"prompt": "Build it."})
	var dep reviewTask
	e.must("POST", "/api/tasks", e.taskBody(p.ID, "Dependent", map[string]any{"needs": []int64{root.ID}}), 201, &dep)
	if dep.TreeID == nil || dep.Review != nil || dep.EffectiveReview != "optional" {
		t.Fatalf("new member %+v", dep)
	}
	tree := *dep.TreeID
	var gotTree struct {
		Review string `json:"review"`
	}
	e.must("PATCH", fmt.Sprintf("/api/trees/%d", tree), map[string]any{"runBy": "agent", "review": "required"}, 200, &gotTree)
	if gotTree.Review != "required" {
		t.Fatalf("tree review %q", gotTree.Review)
	}
	e.must("PATCH", fmt.Sprintf("/api/trees/%d", tree), map[string]any{"review": "sometimes"}, 400, nil)
	e.must("PATCH", fmt.Sprintf("/api/trees/%d", tree), map[string]any{"review": nil}, 400, nil)

	var rootNow reviewTask
	e.must("GET", fmt.Sprintf("/api/tasks/%d", root.ID), nil, 200, &rootNow)
	if rootNow.Review != nil || rootNow.EffectiveReview != "required" {
		t.Fatalf("root inherits %+v", rootNow)
	}

	caller := map[string]string{agentctx.CallerHeader: "1:agent-review"}
	var claim claimOut
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/claim", root.ID), caller, nil, &claim); rec.Code != 201 {
		t.Fatalf("claim: %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(claim.Brief, "Review required") {
		t.Fatalf("brief lacks review:\n%s", claim.Brief)
	}
	// Review changes outside backlog; other fields still do not.
	e.must("PATCH", fmt.Sprintf("/api/tasks/%d", root.ID), map[string]any{"review": "sometimes"}, 400, nil)
	e.must("PATCH", fmt.Sprintf("/api/tasks/%d", root.ID), map[string]any{"prompt": "other"}, 409, nil)
	e.must("PATCH", fmt.Sprintf("/api/tasks/%d", root.ID), map[string]any{"review": "required"}, 200, &rootNow)
	if rootNow.Review == nil || *rootNow.Review != "required" {
		t.Fatalf("own review %+v", rootNow)
	}

	var out struct {
		Task           reviewTask `json:"task"`
		AcceptanceID   *int64     `json:"acceptanceId"`
		ReviewRequired bool       `json:"reviewRequired"`
		Message        string     `json:"message"`
	}
	body := map[string]any{"state": "completed", "summary": "Built.", "complete": true, "requestId": "held"}
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", root.ID), caller, body, &out); rec.Code != 200 {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	if !out.ReviewRequired || out.Message != db.ReviewRequiredMessage || out.AcceptanceID != nil || out.Task.State != "done" || out.Task.AcceptanceID != nil {
		t.Fatalf("held report %+v", out)
	}

	// Optional: the report completes and says nothing about review.
	e.must("PATCH", fmt.Sprintf("/api/tasks/%d", root.ID), map[string]any{"review": "optional"}, 200, nil)
	body["requestId"] = "completes"
	out.Message = ""
	if rec := raw(t, e.h, "POST", fmt.Sprintf("/api/tasks/%d/report", root.ID), caller, body, &out); rec.Code != 200 {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	if out.ReviewRequired || out.Message != "" || out.AcceptanceID == nil {
		t.Fatalf("optional report %+v", out)
	}
}

// Review is validated on create, and is not a schedule field.
func TestReviewValidation(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/review-validation")
	e.must("POST", "/api/tasks", e.taskBody(p.ID, "Bad", map[string]any{"review": "sometimes"}), 400, nil)
	var solo reviewTask
	e.must("POST", "/api/tasks", e.taskBody(p.ID, "Solo", map[string]any{"review": "required"}), 201, &solo)
	if solo.Review == nil || *solo.Review != "required" || solo.EffectiveReview != "required" {
		t.Fatalf("solo %+v", solo)
	}
	e.must("POST", "/api/trees", map[string]any{"title": "T", "review": "sometimes", "tasks": []map[string]any{{"taskId": solo.ID}}}, 400, nil)
	var tree struct {
		Review string `json:"review"`
	}
	e.must("POST", "/api/trees", map[string]any{"title": "T", "review": "required", "tasks": []map[string]any{{"taskId": solo.ID}}}, 201, &tree)
	if tree.Review != "required" {
		t.Fatalf("tree %+v", tree)
	}
	body := e.taskBody(p.ID, "scheduled", map[string]any{"prompt": "go", "cron": "0 2 * * *", "tz": "UTC", "review": "required"})
	e.must("POST", "/api/schedules", body, 400, nil)
}
