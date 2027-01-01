package secretuse

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/remote/remotetest"
)

// dispatchProbe stands in for the trusted side of a single launch. No
// shipped harness implements this interface.
type dispatchProbe struct {
	execution.Adapter
	attach Attach
}

type advertised struct{ *dispatchProbe }

func (advertised) Implements(string) bool { return true }

func (p *dispatchProbe) WithSecretRequests(attach Attach) execution.Launcher {
	p.attach = attach
	return p
}

func (p *dispatchProbe) Features(context.Context) (execution.Capabilities, error) {
	return execution.Capabilities{
		Operations:     map[execution.Op]execution.Availability{execution.OpLaunch: {Available: true}},
		SecretRequests: execution.Availability{Available: true},
	}, nil
}

func prepare(t *testing.T, lifetime context.Context, current func() (Scope, bool), target Target) (Attach, *Owner) {
	t.Helper()
	p := new(dispatchProbe)
	features, _ := p.Features(t.Context())
	var owner Owner
	launcher, err := ForLaunch(lifetime, p, features, current, target, func(o Owner) { owner = o })
	if err != nil || launcher != p || p.attach == nil {
		t.Fatal("missing test dispatcher", err)
	}
	return p.attach, &owner
}

func root(s Scope) RootRun {
	return RootRun{Session: s.Session, ExecutionID: s.ExecutionID, Sandbox: s.Sandbox, Root: true}
}

func TestPrivateLaunchPreflight(t *testing.T) {
	p := new(dispatchProbe)
	features, _ := p.Features(t.Context())
	reject := func(a execution.Adapter, c execution.Capabilities) {
		t.Helper()
		launcher, err := ForLaunch(t.Context(), a, c, func() (Scope, bool) {
			t.Fatal("unsupported adapter reached broker")
			return Scope{}, false
		}, consumer(unexpected), func(Owner) { t.Fatal("unexpected owner") })
		if err != ErrUnavailable || launcher != nil || p.attach != nil {
			t.Fatal("unsupported launch received a capability")
		}
	}
	disabled := features
	disabled.SecretRequests = execution.Availability{}
	reject(p, disabled)
	disabled = features
	disabled.Operations = nil
	reject(p, disabled)
	reject(advertised{p}, features)

	// Even an enabled adapter behind the real worker protocol cannot
	// advertise, forward or recover this local capability.
	worker := remotetest.New(t, 2, map[int64]execution.Adapter{4: p}).Adapter(4)
	got, err := worker.Features(t.Context())
	if err != nil || !got.Operations[execution.OpLaunch].Available || got.SecretRequests.Available {
		t.Fatal("wrong remote preflight", err)
	}
	reject(worker, features)
}

func TestPrivateLaunchPinBeforeConfirmation(t *testing.T) {
	for _, changed := range []bool{false, true} {
		s := scope()
		s.Session.ExternalSessionID = ""
		attach, _ := prepare(t, t.Context(), func() (Scope, bool) { return s, true }, consumer(unexpected))
		s.Session.ExternalSessionID, s.ExecutionID = "session", "turn"
		if changed {
			s.Registration = "replacement"
		}
		_, err := attach(t.Context(), root(s))
		if changed && err != ErrUnavailable || !changed && err != nil {
			t.Fatalf("registration changed=%t: %v", changed, err)
		}
	}
}

func TestPrivateLaunchOrigin(t *testing.T) {
	s := scope()
	s.ExecutionID = "turn"
	attach, _ := prepare(t, t.Context(), func() (Scope, bool) { return s, true }, consumer(unexpected))
	var spoof RootRun
	if err := json.Unmarshal([]byte(`{"root":true,"executionID":"turn","sandbox":"immutable",
		"session":{"connectionId":4,"externalSessionId":"session"},"taskId":2,"callerSession":{}}`), &spoof); err != nil {
		t.Fatal(err)
	}
	if _, err := attach(t.Context(), spoof); err != ErrUnavailable {
		t.Fatal("caller fields granted authority")
	}
	for name, change := range map[string]func(*RootRun){
		"subagent":         func(r *RootRun) { r.Root = false },
		"other execution":  func(r *RootRun) { r.ExecutionID = "other" },
		"other connection": func(r *RootRun) { r.Session.ConnectionID++ },
		"other session":    func(r *RootRun) { r.Session.ExternalSessionID = "other" },
		"other target":     func(r *RootRun) { r.Sandbox = "other" },
	} {
		t.Run(name, func(t *testing.T) {
			attach, o := prepare(t, t.Context(), func() (Scope, bool) { return s, true }, consumer(unexpected))
			r := root(s)
			change(&r)
			if _, err := attach(t.Context(), r); err != ErrUnavailable || o.run != nil {
				t.Fatal("accepted wrong origin")
			}
			if _, err := attach(t.Context(), root(s)); err != ErrUnavailable {
				t.Fatal("reused failed launch")
			}
		})
	}
}

func TestPrivateLaunchRevocation(t *testing.T) {
	for _, cause := range []string{"end", "disconnect", "access", "registration", "installation", "team", "owner", "project", "task", "attempt", "connection", "session", "execution", "target"} {
		t.Run(cause, func(t *testing.T) {
			s := scope()
			s.ExecutionID = "turn"
			now, allowed := s, true
			lifetime, end := context.WithCancel(t.Context())
			defer end()
			channel, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			attach, o := prepare(t, lifetime, func() (Scope, bool) { return now, allowed }, consumer(unexpected))
			a, err := attach(channel, root(s))
			if err != nil {
				t.Fatal(err)
			}
			receipt, err := a.Request("id", "sample", "test", nil)
			if err != nil {
				t.Fatal(err)
			}
			v := review(t, *o)
			if v.Scope != s {
				t.Fatal("wrong owner scope")
			}
			switch cause {
			case "end":
				end()
			case "disconnect":
				disconnect()
			case "access":
				allowed = false
			case "registration":
				now.Registration = "new"
			case "installation":
				now.Installation = "new"
			case "team":
				now.Owner.TeamID++
			case "owner":
				now.Owner.InitiatorUserID++
			case "project":
				now.ProjectID++
			case "task":
				now.TaskID++
			case "attempt":
				now.Attempt++
			case "connection":
				now.Session.ConnectionID++
			case "session":
				now.Session.ExternalSessionID = "new"
			case "execution":
				now.ExecutionID = "new"
			case "target":
				now.Sandbox = "new"
			}
			if _, err := o.Decide(v.Decision, true, []byte("sample")); err == nil {
				t.Fatal("stale decision accepted")
			}
			now, allowed = s, true
			if _, err := a.Status(receipt.Ref); err != ErrUnavailable {
				t.Fatal("old receipt still readable")
			}
			if _, err := a.Request("next", "sample", "test", nil); err != ErrUnavailable {
				t.Fatal("revoked channel reopened")
			}
			if _, err := attach(t.Context(), root(s)); err != ErrUnavailable {
				t.Fatal("reconnect recreated authority")
			}
		})
	}
}
