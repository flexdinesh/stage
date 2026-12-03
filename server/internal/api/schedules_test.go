package api_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type schedule struct {
	ID            int64        `json:"id"`
	ProjectID     int64        `json:"projectId"`
	ProjectTitle  string       `json:"projectTitle"`
	Title         string       `json:"title"`
	Cron          string       `json:"cron"`
	Tz            string       `json:"tz"`
	Paused        bool         `json:"paused"`
	RunBy         string       `json:"runBy"`
	ConnectionID  *int64       `json:"connectionId"`
	NextRunAt     *time.Time   `json:"nextRunAt"`
	LastRunAt     *time.Time   `json:"lastRunAt"`
	LastTaskID    *int64       `json:"lastTaskId"`
	LastTaskState *string      `json:"lastTaskState"`
	Attachments   []attachment `json:"attachments"`
	Runs          []struct {
		Outcome string `json:"outcome"`
		TaskID  *int64 `json:"taskId"`
		Detail  string `json:"detail"`
		Task    *task  `json:"task"`
	} `json:"runs"`
}

type startTask struct {
	task
	ScheduleID    *int64  `json:"scheduleId"`
	ScheduleTitle *string `json:"scheduleTitle"`
}

// TestRemovedOneShotStart: startLocal and startTz were removed in API v9.
func TestRemovedOneShotStart(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/start")
	tk := e.task(p.ID, "later", nil)
	path := fmt.Sprintf("/api/tasks/%d", tk.ID)
	for _, field := range []string{"startLocal", "startTz"} {
		create := e.taskBody(p.ID, "timed", map[string]any{"prompt": "x", field: "2999-01-01T10:00"})
		var out errOut
		e.must("POST", "/api/tasks", create, 400, &out)
		if !strings.Contains(out.Error, field+" was removed in API v9") {
			t.Fatalf("create %s: %+v", field, out)
		}
		e.must("PATCH", path, map[string]any{field: nil}, 400, &out)
		if !strings.Contains(out.Error, field+" was removed in API v9") {
			t.Fatalf("update %s: %+v", field, out)
		}
	}
	var raw map[string]any
	e.must("GET", path, nil, 200, &raw)
	for _, field := range []string{"startAt", "startTz"} {
		if _, ok := raw[field]; ok {
			t.Fatalf("task JSON still has %s: %v", field, raw)
		}
	}
}

func TestSchedulesAPI(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/sched")
	img := e.mustUpload("s.png")
	base := e.taskBody(p.ID, "nightly", map[string]any{"prompt": "bump deps", "tz": "Asia/Kolkata"})
	with := func(extra map[string]any) map[string]any {
		b := map[string]any{}
		for k, v := range base {
			b[k] = v
		}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	for name, extra := range map[string]map[string]any{
		"bad cron": {"cron": "61 * * * *"},
		"every":    {"cron": "@every 5m"},
		"cron tz":  {"cron": "CRON_TZ=UTC 0 2 * * *"},
		"bad tz":   {"cron": "0 2 * * *", "tz": "Nope/Zone"},
		"no cron":  {},
		"no title": {"cron": "0 2 * * *", "title": ""},
		"needs":    {"cron": "0 2 * * *", "needs": []int64{1}},
	} {
		if code := e.do("POST", "/api/schedules", with(extra), nil); code != 400 {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	e.must("POST", "/api/schedules", with(map[string]any{"cron": "0 2 * * *", "projectId": 999}), 404, nil)

	var sc schedule
	e.must("POST", "/api/schedules", with(map[string]any{"cron": "0 2 * * *", "attachmentIds": []int64{img.ID}}), 201, &sc)
	if sc.Cron != "0 2 * * *" || sc.Tz != "Asia/Kolkata" || sc.ProjectTitle == "" || sc.NextRunAt == nil ||
		!sc.NextRunAt.After(time.Now()) || len(sc.Attachments) != 1 || sc.LastRunAt != nil || sc.LastTaskID != nil {
		t.Fatalf("created = %+v", sc)
	}
	// 02:00 IST is 20:30 UTC.
	if h, m := sc.NextRunAt.UTC().Hour(), sc.NextRunAt.UTC().Minute(); h != 20 || m != 30 {
		t.Fatalf("nextRunAt = %v", sc.NextRunAt)
	}
	// Schedule images are not staged uploads: a task cannot take them.
	e.must("POST", "/api/tasks", e.taskBody(p.ID, "steal", map[string]any{"attachmentIds": []int64{img.ID}}), 400, nil)

	path := fmt.Sprintf("/api/schedules/%d", sc.ID)
	var tk startTask
	e.must("POST", path+"/run", nil, 201, &tk)
	if tk.State != "running" || tk.ScheduleID == nil || *tk.ScheduleID != sc.ID || tk.ScheduleTitle == nil || *tk.ScheduleTitle != "nightly" ||
		len(tk.Attachments) != 1 || tk.Attachments[0].ID == img.ID {
		t.Fatalf("run now = %+v", tk)
	}
	if last := e.fake.Launched[len(e.fake.Launched)-1]; len(last.Attachments) != 1 {
		t.Fatalf("launched without image: %+v", last)
	}

	var detail schedule
	e.must("GET", path, nil, 200, &detail)
	if len(detail.Runs) != 1 || detail.Runs[0].Outcome != "manual" || detail.Runs[0].Task == nil || detail.Runs[0].Task.ID != tk.ID ||
		detail.LastTaskID == nil || *detail.LastTaskID != tk.ID || detail.LastTaskState == nil || *detail.LastTaskState != "running" {
		t.Fatalf("detail = %+v", detail)
	}
	if !detail.NextRunAt.Equal(*sc.NextRunAt) {
		t.Fatalf("run now moved nextRunAt: %v -> %v", sc.NextRunAt, detail.NextRunAt)
	}

	var got schedule
	e.must("PATCH", path, map[string]any{"paused": true}, 200, &got)
	if !got.Paused || got.NextRunAt != nil {
		t.Fatalf("paused = %+v", got)
	}
	var list struct {
		Schedules []schedule `json:"schedules"`
	}
	e.must("GET", "/api/schedules?dueWithin=48h", nil, 200, &list)
	if len(list.Schedules) != 0 {
		t.Fatalf("paused listed as due: %+v", list.Schedules)
	}
	e.must("PATCH", path, map[string]any{"paused": false, "cron": "30 9 * * 1-5", "title": "weekday"}, 200, &got)
	if got.Paused || got.NextRunAt == nil || got.Cron != "30 9 * * 1-5" || got.Title != "weekday" {
		t.Fatalf("resumed = %+v", got)
	}
	e.must("PATCH", path, map[string]any{"cron": "@every 1m"}, 400, nil)
	e.must("PATCH", path, map[string]any{"tz": nil}, 400, nil)
	e.must("PATCH", path, map[string]any{"attachmentIds": []int64{}}, 200, &got)
	if len(got.Attachments) != 0 {
		t.Fatalf("images after clear = %+v", got.Attachments)
	}
	e.must("GET", "/api/schedules?dueWithin=200h", nil, 200, &list)
	if len(list.Schedules) != 1 {
		t.Fatalf("dueWithin list = %+v", list.Schedules)
	}
	e.must("GET", fmt.Sprintf("/api/schedules?project=%d", p.ID+1), nil, 200, &list)
	if len(list.Schedules) != 0 {
		t.Fatalf("other project list = %+v", list.Schedules)
	}
	e.must("GET", "/api/schedules?dueWithin=soon", nil, 400, nil)

	var preview struct {
		Next []time.Time `json:"next"`
	}
	e.must("POST", "/api/schedules/preview", map[string]any{"cron": "0 2 * * 1-5", "tz": "Asia/Kolkata"}, 200, &preview)
	if len(preview.Next) != 3 || !preview.Next[0].After(time.Now()) || !preview.Next[1].After(preview.Next[0]) {
		t.Fatalf("preview = %+v", preview)
	}
	e.must("POST", "/api/schedules/preview", map[string]any{"cron": "nope", "tz": "UTC"}, 400, nil)

	e.must("DELETE", path, nil, 204, nil)
	e.must("GET", path, nil, 404, nil)
	e.must("DELETE", path, nil, 404, nil)
	var after startTask
	e.must("GET", fmt.Sprintf("/api/tasks/%d", tk.ID), nil, 200, &after)
	if after.ScheduleID != nil || after.ScheduleTitle != nil {
		t.Fatalf("task after schedule delete = %+v", after)
	}
}

// TestScheduleRunByAgent: a schedule run by agent saves live without a
// harness; Run now spawns a backlog task run by agent and launches nothing;
// switching it to Stage needs a harness or a pause (ADR 0024).
func TestScheduleRunByAgent(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/sched-agent")
	body := map[string]any{"projectId": p.ID, "title": "triage", "cron": "0 2 * * *", "tz": "UTC", "runBy": "agent"}
	var sc schedule
	e.must("POST", "/api/schedules", body, 201, &sc)
	if sc.RunBy != "agent" || sc.ConnectionID != nil || sc.Paused || sc.NextRunAt == nil {
		t.Fatalf("created = %+v", sc)
	}
	// A connection still needs its workspace.
	e.must("POST", "/api/schedules", map[string]any{"projectId": p.ID, "connectionId": 1, "title": "x", "cron": "0 2 * * *", "tz": "UTC", "runBy": "agent"}, 409, nil)
	e.must("POST", "/api/schedules", map[string]any{"projectId": p.ID, "title": "x", "cron": "0 2 * * *", "tz": "UTC", "runBy": "robot"}, 400, nil)
	var stage schedule
	e.must("POST", "/api/schedules", e.taskBody(p.ID, "nightly", map[string]any{"cron": "0 2 * * *", "tz": "UTC"}), 201, &stage)
	if stage.RunBy != "stage" {
		t.Fatalf("default run by = %q", stage.RunBy)
	}

	path := fmt.Sprintf("/api/schedules/%d", sc.ID)
	launched := len(e.fake.Launched)
	var tk startTask
	e.must("POST", path+"/run", nil, 201, &tk)
	if tk.State != "backlog" || tk.RunBy != "agent" || tk.ScheduleID == nil || *tk.ScheduleID != sc.ID {
		t.Fatalf("run now = %+v", tk)
	}
	if len(e.fake.Launched) != launched {
		t.Fatalf("run now launched %d", len(e.fake.Launched)-launched)
	}
	var detail schedule
	e.must("GET", path, nil, 200, &detail)
	if len(detail.Runs) != 1 || detail.Runs[0].Outcome != "manual" || detail.Runs[0].Task == nil || detail.Runs[0].Task.RunBy != "agent" {
		t.Fatalf("detail = %+v", detail)
	}

	e.must("PATCH", path, map[string]any{"runBy": "stage"}, 409, nil)
	e.must("PATCH", path, map[string]any{"runBy": "robot"}, 400, nil)
	var got schedule
	e.must("PATCH", path, map[string]any{"runBy": "stage", "paused": true}, 200, &got)
	if got.RunBy != "stage" || !got.Paused {
		t.Fatalf("to stage = %+v", got)
	}
	e.must("POST", path+"/run", nil, 409, nil)
}
