package secretuse

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func scope() Scope {
	return Scope{Installation: "test", Registration: "machine-1", Sandbox: "immutable",
		ProjectID: 1, TaskID: 2, Attempt: 1,
		Owner:   db.AttemptIdentity{TeamID: 1, InitiatorUserID: 3, Kind: db.InitiatorUser},
		Session: execution.SessionRef{ConnectionID: 4, ExternalSessionID: "session"}}
}

func command() Command { return Command{Executable: "/probe", Args: []string{"consume"}, Dir: "/"} }

type consumer func(context.Context, Command, io.Reader) State

func (f consumer) SandboxID() string                                     { return "immutable" }
func (f consumer) Accepts(c Command) bool                                { return c.Executable == "/probe" && c.Dir == "/" }
func (f consumer) Run(ctx context.Context, c Command, r io.Reader) State { return f(ctx, c, r) }

func bind(t *testing.T, ctx context.Context, f consumer) (Agent, Owner) {
	t.Helper()
	a, o, err := Bind(ctx, scope(), f)
	if err != nil {
		t.Fatal(err)
	}
	return a, o
}

func review(t *testing.T, o Owner) Review {
	t.Helper()
	v, err := o.Review()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func unexpected(context.Context, Command, io.Reader) State { panic("unexpected secret delivery") }

func TestChannelBinding(t *testing.T) {
	s := scope()
	s.Owner.Kind = db.InitiatorAgent
	if _, _, err := Bind(t.Context(), s, consumer(unexpected)); err != ErrUnavailable {
		t.Fatal("accepted agent as owner")
	}
	a, o := bind(t, t.Context(), unexpected)
	// Even a launch with identical metadata receives fresh authority.
	other, second := bind(t, t.Context(), unexpected)
	receipt, err := a.Request("id", "key", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	v := review(t, o)
	if v.Scope != scope() || v.Receipt != receipt || v.Command != nil {
		t.Fatal("wrong review")
	}
	if _, err = other.Status(receipt.Ref); err != ErrUnavailable {
		t.Fatal("reference crossed bindings")
	}
	if _, err = other.Propose(receipt.Ref, command()); err != ErrUnavailable {
		t.Fatal("other run proposed command")
	}
	if _, err = second.Decide(v.Decision, true, []byte("sample")); err != ErrConflict {
		t.Fatal("owner crossed bindings")
	}
	if _, err = o.Decide(receipt.Ref, true, []byte("sample")); err != ErrConflict {
		t.Fatal("reference approved itself")
	}
	if r, err := o.Decide(v.Decision, false, nil); err != nil || r.State != Denied {
		t.Fatal(r.State, err)
	}
	if replay, err := a.Request("id", "key", "test", nil); err != nil || replay.State != Denied {
		t.Fatal("denial reopened")
	}
}

func TestDeferredReview(t *testing.T) {
	calls := 0
	a, o := bind(t, t.Context(), func(_ context.Context, c Command, r io.Reader) State {
		calls++
		want := command()
		if !same(&want, &c) {
			t.Fatal("command changed after review")
		}
		line, err := io.ReadAll(r)
		if err != nil || string(line) != "sample value\n" {
			t.Fatal("wrong stdin")
		}
		return State("untrusted output")
	})
	first, err := a.Request("id", "key", "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	initial := review(t, o)
	input := []byte("sample value")
	ready, err := o.Decide(initial.Decision, true, input)
	if err != nil || ready.State != Ready || calls != 0 || !bytes.Equal(input, make([]byte, len(input))) {
		t.Fatal("reservation consumed or retained input")
	}
	if _, err = a.Request("other", "key", "test", nil); err != ErrBusy {
		t.Fatal("concurrent request accepted")
	}
	cmd := command()
	proposed, err := a.Propose(first.Ref, cmd)
	if err != nil || proposed.State != Approval {
		t.Fatal(err)
	}
	cmd.Args[0] = "changed"
	if _, err = a.Propose(first.Ref, cmd); err != ErrConflict {
		t.Fatal("changed command accepted")
	}
	if _, err = o.Decide(initial.Decision, true, nil); err != ErrConflict {
		t.Fatal("old approval reused")
	}
	next := review(t, o)
	next.Command.Args[0] = "changed"
	if _, err = o.Decide(next.Decision, true, []byte("different")); err != ErrInvalid {
		t.Fatal("value replaced")
	}
	result, err := o.Decide(next.Decision, true, nil)
	if err != nil || result.State != Unknown {
		t.Fatal("untrusted outcome escaped")
	}
	for _, retry := range []func() (Receipt, error){
		func() (Receipt, error) { return a.Request("id", "key", "test", nil) },
		func() (Receipt, error) { return a.Propose(first.Ref, command()) },
		func() (Receipt, error) { return a.Status(first.Ref) },
	} {
		got, err := retry()
		if got != result || err != nil {
			t.Fatal("retry lost receipt")
		}
	}
	if calls != 1 {
		t.Fatal("duplicate delivery")
	}
	data, err := json.Marshal(result)
	if err != nil || bytes.Contains(data, []byte("sample")) || bytes.Contains(data, []byte("untrusted")) {
		t.Fatal("receipt contained private data")
	}
}

func TestSpendBeforeDispatch(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	a, o := bind(t, t.Context(), func(ctx context.Context, c Command, r io.Reader) State {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return Failed
	})
	cmd := command()
	receipt, err := a.Request("id", "key", "test", &cmd)
	if err != nil {
		t.Fatal(err)
	}
	v := review(t, o)
	done := make(chan State, 1)
	go func() { r, _ := o.Decide(v.Decision, true, []byte("sample")); done <- r.State }()
	<-started
	if r, err := a.Status(receipt.Ref); err != nil || r.State != Running {
		t.Fatal("missing running state")
	}
	if _, err := o.Decide(v.Decision, true, []byte("sample")); err != ErrConflict {
		t.Fatal("duplicate dispatch")
	}
	close(release)
	if <-done != Failed {
		t.Fatal("wrong outcome")
	}
	if r, err := a.Request("id", "key", "test", &cmd); err != nil || r.State != Failed {
		t.Fatal("failure reopened")
	}
	cmd.Dir = "/changed"
	if _, err := a.Request("id", "key", "test", &cmd); err != ErrConflict {
		t.Fatal("changed retry accepted")
	}
}

func TestDiscardHeldInput(t *testing.T) {
	for _, action := range []string{"expire", "revoke", "deny"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				a, o := bind(t, ctx, unexpected)
				r, err := a.Request("id", "key", "test", nil)
				if err != nil {
					t.Fatal(err)
				}
				time.Sleep(lifetime - time.Second)
				if _, err = o.Decide(review(t, o).Decision, true, []byte("sample")); err != nil {
					t.Fatal(err)
				}
				held := a.run.active.line
				if _, err = a.Propose(r.Ref, command()); err != nil {
					t.Fatal(err)
				}
				v := review(t, o)
				switch action {
				case "expire":
					time.Sleep(time.Second)
				case "revoke":
					cancel()
				case "deny":
					if _, err = o.Decide(v.Decision, false, nil); err != nil {
						t.Fatal(err)
					}
				}
				synctest.Wait()
				if len(held) == 0 || !bytes.Equal(held, make([]byte, len(held))) {
					t.Fatal("held input not erased")
				}
				if _, err = o.Decide(v.Decision, true, nil); err != ErrConflict {
					t.Fatal("stale approval succeeded")
				}
				if action == "revoke" {
					if _, err = a.Status(r.Ref); err != ErrUnavailable {
						t.Fatal("revoked channel still usable")
					}
				}
			})
		})
	}
}

func TestRejectUnsafeInput(t *testing.T) {
	a, o := bind(t, t.Context(), unexpected)
	for _, arg := range []string{"two\nlines", "\x00", "bidi\u202e", strings.Repeat("x", 8193)} {
		c := command()
		c.Args = []string{arg}
		if _, err := a.Request("id", "key", "test", &c); err != ErrUnavailable {
			t.Fatal("unsafe argv")
		}
	}
	if _, err := a.Request("id", "key", "test", nil); err != nil {
		t.Fatal(err)
	}
	v := review(t, o)
	for _, value := range []string{"", "two\nlines", "a\r", "\x00", "\xff", strings.Repeat("x", 4097)} {
		buf := []byte(value)
		if _, err := o.Decide(v.Decision, true, buf); err != ErrInvalid || slices.ContainsFunc(buf, func(b byte) bool { return b != 0 }) {
			t.Fatal("invalid input accepted or retained")
		}
	}
}

type movable struct {
	consumer
	id string
}

func (m *movable) SandboxID() string { return m.id }

func TestChangedSandbox(t *testing.T) {
	target := &movable{consumer: unexpected, id: "other"}
	if _, _, err := Bind(t.Context(), scope(), target); err != ErrUnavailable {
		t.Fatal("accepted wrong sandbox")
	}
	target.id = scope().Sandbox
	a, o, err := Bind(t.Context(), scope(), target)
	if err != nil {
		t.Fatal(err)
	}
	cmd := command()
	r, err := a.Request("id", "key", "test", &cmd)
	if err != nil {
		t.Fatal(err)
	}
	decision := review(t, o).Decision
	target.id = "replacement"
	if _, err = o.Decide(decision, true, []byte("sample")); err != ErrConflict {
		t.Fatal("old target approval accepted")
	}
	if got, err := a.Status(r.Ref); err != nil || got.State != Expired {
		t.Fatal("changed target did not expire request")
	}
}

func TestDispatchDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, o := bind(t, t.Context(), func(ctx context.Context, c Command, r io.Reader) State {
			<-ctx.Done()
			return Succeeded
		})
		cmd := command()
		if _, err := a.Request("id", "key", "test", &cmd); err != nil {
			t.Fatal(err)
		}
		result, err := o.Decide(review(t, o).Decision, true, []byte("sample"))
		if err != nil || result.State != Unknown {
			t.Fatal("deadline reported a definite outcome")
		}
		replay, err := a.Request("id", "key", "test", &cmd)
		if err != nil || replay != result {
			t.Fatal("uncertain dispatch retried")
		}
	})
}
