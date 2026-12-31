package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/claudecode/claudetest"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/t3"
)

type outsideOut struct {
	Sessions []struct {
		ConnectionID int64  `json:"connectionId"`
		ID           string `json:"id"`
		Title        string `json:"title"`
		Directory    string `json:"directory"`
	} `json:"sessions"`
	Sources []struct {
		ConnectionID int64  `json:"connectionId"`
		Available    bool   `json:"available"`
		Reason       string `json:"reason"`
	} `json:"sources"`
}

var outsidePath = fmt.Sprintf("/api/machines/%d/sessions", db.LocalMachine)

// The machine's outside sessions leave out the ones tasks own, and are a
// person's view only.
func TestOutsideSessions(t *testing.T) {
	e := newEnv(t)
	p := e.project("/srv/app")
	var started task
	e.must(http.MethodPost, fmt.Sprintf("/api/tasks/%d/start", e.task(p.ID, "Stage work", nil).ID), nil, http.StatusOK, &started)
	r, err := e.fake.LaunchThread(t.Context(), t3.LaunchInput{ProjectID: p.T3ProjectID, Title: "Explore caching"})
	outside := mustValue(t, r, err).ThreadID

	var out outsideOut
	e.must(http.MethodGet, outsidePath, nil, http.StatusOK, &out)
	if len(out.Sessions) != 1 || out.Sessions[0].ID != outside || out.Sessions[0].Title != "Explore caching" || out.Sessions[0].Directory != "/srv/app" {
		t.Fatalf("sessions %+v (task's %s)", out.Sessions, *started.ExternalSessionID)
	}
	if len(out.Sources) != 1 || !out.Sources[0].Available {
		t.Fatalf("sources %+v", out.Sources)
	}

	var denied errOut
	if w := raw(t, e.h, http.MethodGet, outsidePath, map[string]string{principal.ToolTransportHeader: "mcp"}, nil, &denied); w.Code != http.StatusForbidden || denied.Code != "principal_forbidden" {
		t.Fatalf("MCP: %d %+v", w.Code, denied)
	}
	e.must(http.MethodGet, "/api/machines/999/sessions", nil, http.StatusNotFound, nil)
}

// failingLister declares the list, but its harness does not answer.
type failingLister struct{ execution.Adapter }

func (a failingLister) Features(ctx context.Context) (execution.Capabilities, error) {
	c, err := a.Adapter.Features(ctx)
	if err == nil {
		c.Operations[execution.OpSessionList] = execution.Availability{Available: true}
	}
	return c, err
}

func (failingLister) ActiveSessions(context.Context) (execution.ActiveSessions, error) {
	return execution.ActiveSessions{}, errors.New("secret upstream detail")
}

// A connection that cannot list, or fails to, says why beside the others'
// sessions.
func TestOutsideSessionsPerConnection(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		wrap         func(execution.Adapter) execution.Adapter
	}{
		{"unsupported", "Claude Code does not report sessions started outside Stage.", func(a execution.Adapter) execution.Adapter { return a }},
		{"failed", "Its active sessions could not be read. Stage tries again.", func(a execution.Adapter) execution.Adapter { return failingLister{a} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, fake := claudetest.New(t), t3.NewFake()
			var claudeID, t3ID int64
			e := newEnv(t, func(d *api.Deps) {
				sw, err := d.Store.SwitchInstance(t.Context(), db.LocalMachine, claudecode.Descriptor, f.ConfigDir(), "Local Claude", 0)
				claudeID = mustValue(t, sw, err).New
				t3ID = d.Store.ActiveID(db.LocalMachine, t3.Kind)
				d.Harnesses = harness.MustRegistry(claudecode.Descriptor, t3.Descriptor)
				d.Engine = engine.NewWithAdapters(d.Store, d.Harnesses, map[int64]execution.Adapter{claudeID: c.wrap(f.Adapter(claudeID)), t3ID: t3.NewAdapter(fake)}, d.Logger)
			})
			if _, err := fake.LaunchThread(t.Context(), t3.LaunchInput{ProjectID: fake.AddProject("app", "/srv/app").ID, Title: "Explore caching"}); err != nil {
				t.Fatal(err)
			}
			var out outsideOut
			e.must(http.MethodGet, outsidePath, nil, http.StatusOK, &out)
			if len(out.Sessions) != 1 || out.Sessions[0].ConnectionID != t3ID || len(out.Sources) != 2 {
				t.Fatalf("answer %+v", out)
			}
			for _, s := range out.Sources {
				if s.ConnectionID == claudeID && (s.Available || s.Reason != c.reason) || s.ConnectionID == t3ID && !s.Available {
					t.Fatalf("source %+v", s)
				}
			}
		})
	}
}
