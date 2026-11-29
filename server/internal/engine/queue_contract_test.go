package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/execution"
)

type hostedQueue struct {
	*hostedHarness
	off      bool
	messages []execution.QueuedMessage
	steered  []string
	ref      execution.SessionRef
}

func (f *hostedQueue) Features(ctx context.Context) (execution.Capabilities, error) {
	caps, err := f.hostedHarness.Features(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	caps.Operations[execution.OpQueueManage] = execution.Availability{Available: !f.off, Reason: "Manage queued messages in Hosted."}
	caps.Operations[execution.OpQueueEdit] = execution.Availability{Available: !f.off, Reason: "Edit queued messages in Hosted."}
	caps.Operations[execution.OpQueueReorder] = execution.Availability{Available: !f.off, Reason: "Reorder queued messages in Hosted."}
	return caps, err
}

func (f *hostedQueue) EditQueued(_ context.Context, ref execution.SessionRef, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ref = ref
	i := slices.IndexFunc(f.messages, func(m execution.QueuedMessage) bool { return m.ID == id })
	if i < 0 {
		return execution.ErrNotFound
	}
	f.messages[i].Text = text
	return nil
}

func (f *hostedQueue) MoveQueued(_ context.Context, ref execution.SessionRef, id, before string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ref = ref
	i := slices.IndexFunc(f.messages, func(m execution.QueuedMessage) bool { return m.ID == id })
	if i < 0 {
		return execution.ErrNotFound
	}
	message := f.messages[i]
	rest := slices.Delete(slices.Clone(f.messages), i, i+1)
	target := len(rest)
	if before != "" {
		target = slices.IndexFunc(rest, func(m execution.QueuedMessage) bool { return m.ID == before })
		if target < 0 {
			return &execution.Busy{Reason: "The message to move before is no longer queued."}
		}
	}
	f.messages = slices.Insert(rest, target, message)
	return nil
}

func (f *hostedQueue) order() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := make([]string, 0, len(f.messages))
	for _, m := range f.messages {
		ids = append(ids, m.ID)
	}
	return ids
}

func (f *hostedQueue) Queued(_ context.Context, ref execution.SessionRef) ([]execution.QueuedMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ref = ref
	return slices.Clone(f.messages), nil
}

func (f *hostedQueue) CancelQueued(_ context.Context, ref execution.SessionRef, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.remove(ref, id)
}

func (f *hostedQueue) PromoteQueued(_ context.Context, ref execution.SessionRef, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.remove(ref, id); err != nil {
		return err
	}
	f.steered = append(f.steered, id)
	return nil
}

func (f *hostedQueue) remove(ref execution.SessionRef, id string) error {
	f.ref = ref
	i := slices.IndexFunc(f.messages, func(m execution.QueuedMessage) bool { return m.ID == id })
	if i < 0 {
		return execution.ErrNotFound
	}
	f.messages = slices.Delete(f.messages, i, i+1)
	return nil
}

func TestContractQueueManagement(t *testing.T) {
	forPlacements(t, func(t *testing.T, p placement) {
		now := time.Date(2026, 11, 29, 4, 30, 0, 0, time.UTC)
		const cancelID, steerID, moveID = "cancel/1", "promote-2", "move-3"
		f := &hostedQueue{
			hostedHarness: &hostedHarness{fakeBase: fakeBase{workspace: "volume://v2"}, surface: true},
			messages: []execution.QueuedMessage{
				{ID: cancelID, Text: strings.Repeat("界", 2001), Delivery: execution.DeliveryQueue, CreatedAt: now, Source: "stage"},
				{ID: steerID, Text: "private steer", Delivery: execution.DeliveryQueue, CreatedAt: now, Source: "harness"},
				{ID: moveID, Text: "private move", Delivery: execution.DeliveryQueue, CreatedAt: now, Source: "stage"},
			},
		}
		store, svc, task := v2Setup(t, p, "hosted", f)
		running, err := svc.Coordinator.StartTask(t.Context(), task.ID)
		if err != nil || running.Session == nil {
			t.Fatal(running, err)
		}
		session := *running.Session
		foreign := execution.SessionRef{ConnectionID: session.ConnectionID, ExternalSessionID: "another-session"}
		router := api.NewRouter(api.Deps{Store: store, Engine: svc, Harnesses: v2Harnesses})
		requestBody := func(method, path, body string, caller execution.SessionRef, status int, contains string) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(method, fmt.Sprintf("/api/tasks/%d/queue%s", task.ID, path), strings.NewReader(body))
			req.Header.Set(agentctx.CallerHeader, fmt.Sprintf("%d:%s", caller.ConnectionID, caller.ExternalSessionID))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != status || !strings.Contains(rec.Body.String(), contains) {
				t.Fatalf("%s %s: HTTP %d %s", method, path, rec.Code, rec.Body)
			}
			return rec
		}
		request := func(method, path string, caller execution.SessionRef, status int, contains string) *httptest.ResponseRecorder {
			t.Helper()
			return requestBody(method, path, "", caller, status, contains)
		}
		rec := request(http.MethodGet, "", session, 200, "private steer")
		var queue client.SessionQueue
		if err := json.Unmarshal(rec.Body.Bytes(), &queue); err != nil {
			t.Fatal(err)
		}
		if len(queue.Messages) != 3 || queue.Messages[0] != (execution.QueuedMessage{
			ID: cancelID, Text: strings.Repeat("界", 2000), Delivery: execution.DeliveryQueue, CreatedAt: now, Source: "stage", Truncated: true,
		}) || queue.Messages[1].ID != steerID || queue.Messages[1].Source != "harness" || queue.Messages[1].Truncated {
			t.Fatalf("queue metadata, order or preview did not cross the boundary")
		}
		edit, move := "/"+steerID, "/"+moveID+"/move"
		requestBody(http.MethodPatch, edit, `{"text":"revised"}`, session, 403, "self_action_forbidden")
		requestBody(http.MethodPost, move, `{}`, session, 403, "self_action_forbidden")
		requestBody(http.MethodPatch, edit, `{"text":"  "}`, foreign, 400, "message text is required")
		requestBody(http.MethodPatch, edit, `{"text":"revised steer"}`, foreign, 204, "")
		requestBody(http.MethodPatch, "/gone", `{"text":"revised"}`, foreign, 404, "queued message is no longer pending")
		requestBody(http.MethodPost, move, `{"before":"`+cancelID+`"}`, foreign, 204, "")
		if got := f.order(); !slices.Equal(got, []string{moveID, cancelID, steerID}) {
			t.Fatalf("order after move before %q", got)
		}
		requestBody(http.MethodPost, move, `{}`, foreign, 204, "")
		if got := f.order(); !slices.Equal(got, []string{cancelID, steerID, moveID}) {
			t.Fatalf("order after move to end %q", got)
		}
		requestBody(http.MethodPost, move, `{"before":"gone"}`, foreign, 409, "no longer queued")
		requestBody(http.MethodPost, move, `{"before":"`+moveID+`"}`, foreign, 400, "cannot move before itself")
		requestBody(http.MethodPost, "/gone/move", `{}`, foreign, 404, "queued message is no longer pending")
		rec = request(http.MethodGet, "", foreign, 200, "revised steer")
		if strings.Contains(rec.Body.String(), "private steer") {
			t.Fatalf("edit did not replace the text: %s", rec.Body)
		}
		requestBody(http.MethodDelete, "/"+moveID, "", foreign, 204, "")
		del, promote := "/"+url.PathEscape(cancelID), "/"+steerID+"/steer"
		request(http.MethodDelete, del, session, 403, "self_action_forbidden")
		request(http.MethodPost, promote, session, 403, "self_action_forbidden")
		request(http.MethodDelete, del, foreign, 204, "")
		request(http.MethodDelete, del, foreign, 404, "queued message is no longer pending")
		request(http.MethodPost, promote, foreign, 204, "")
		request(http.MethodPost, promote, foreign, 404, "queued message is no longer pending")
		request(http.MethodGet, "", session, 200, `"messages":[]`)

		f.mu.Lock()
		steered, ref := slices.Clone(f.steered), f.ref
		f.off = true
		f.mu.Unlock()
		if !slices.Equal(steered, []string{steerID}) || ref != session {
			t.Fatalf("steered %q in %v", steered, ref)
		}
		request(http.MethodGet, "", foreign, 409, "Manage queued messages in Hosted.")
		request(http.MethodDelete, del, foreign, 409, "operation_unavailable")
		request(http.MethodPost, promote, foreign, 409, "operation_unavailable")
		requestBody(http.MethodPatch, edit, `{"text":"revised"}`, foreign, 409, "Edit queued messages in Hosted.")
		requestBody(http.MethodPost, move, `{}`, foreign, 409, "Reorder queued messages in Hosted.")

		events, err := store.TaskEvents(t.Context(), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		var details []string
		for _, event := range events {
			if event.Cause != nil && event.Cause.Kind == "session_queue" {
				if event.Cause.Session == nil || *event.Cause.Session != foreign || event.Cause.TaskID != task.ID {
					t.Fatalf("queue event attribution: %+v", event)
				}
				details = append(details, event.Detail)
			}
		}
		if !slices.Equal(details, []string{
			"Queued message edited from Stage", "Queued message moved from Stage", "Queued message moved from Stage",
			"Queued message cancelled from Stage", "Queued message cancelled from Stage", "Queued message steered from Stage",
		}) {
			t.Fatalf("queue events %q", details)
		}
	})
}
