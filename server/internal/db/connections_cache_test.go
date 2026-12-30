package db

import (
	"context"
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// readHook is an engine whose reads can fail, or run a hook after they
// finish and before their caller sees the rows.
type readHook struct {
	store.Engine
	after func()
	err   error
}

func (e *readHook) Read(ctx context.Context, fn func(store.Tx) error) error {
	if e.err != nil {
		return e.err
	}
	err := e.Engine.Read(ctx, fn)
	if after := e.after; after != nil {
		e.after = nil
		after()
	}
	return err
}

// A connection retired while its rows are being read must not come back from
// the cache.
func TestConnectionCacheDropsReadOverlappingWrite(t *testing.T) {
	_, ctx, pool := connectionStore(t)
	e := &readHook{Engine: pool}
	s := NewStore(e)
	const id int64 = 1
	e.after = func() {
		if err := s.RetireConnection(ctx, id, 0); err != nil {
			t.Error(err)
		}
	}
	s.ActiveConnections() // the overlapped read
	if got := s.ActiveConnections(); len(got) != 0 || connectionActive(t, s, id) || s.ActiveID(LocalMachine, t3.Kind) != 0 {
		t.Fatalf("retired connection still cached as active: %+v", got)
	}
}

// Connections that can't be read are unknown: never none, and never active on
// the word of rows a write superseded.
func TestConnectionReadFailureIsNotAbsence(t *testing.T) {
	_, ctx, pool := connectionStore(t)
	down := errors.New("database unavailable")
	e := &readHook{Engine: pool, err: down}
	s := NewStore(e)
	const id int64 = 1
	unknown := func(when string) {
		t.Helper()
		if got, err := s.CurrentActiveConnections(); !errors.Is(err, down) {
			t.Fatalf("%s: active connections %+v %v", when, got, err)
		}
		if got, err := s.CurrentActiveID(LocalMachine, t3.Kind); !errors.Is(err, down) {
			t.Fatalf("%s: active id %d %v", when, got, err)
		}
		if active, err := s.ConnectionActive(id); !errors.Is(err, down) {
			t.Fatalf("%s: active %v %v", when, active, err)
		}
	}
	unknown("never read")
	if machine, err := s.ConnectionMachine(id); !errors.Is(err, down) {
		t.Fatalf("machine %d %v before any read", machine, err)
	}

	e.err = nil
	if !connectionActive(t, s, id) {
		t.Fatal("connection not active once readable")
	}
	if err := s.RetireConnection(ctx, id, 0); err != nil {
		t.Fatal(err)
	}
	e.err = down
	unknown("after a write")
	// Its machine and harness never change, so the last known rows answer.
	if machine := connectionMachine(t, s, id); machine != LocalMachine || s.Harness(id) != t3.Kind {
		t.Fatalf("last known connection: machine %d harness %q", machine, s.Harness(id))
	}

	e.err = nil
	if got, err := s.CurrentActiveConnections(); err != nil || len(got) != 0 {
		t.Fatalf("active connections after recovery %+v %v", got, err)
	}
}
