package claudecode

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// Wake marks session id as being delivered to by a Send until the returned
// func runs (tests of the guard without racing a Send).
func (a *Adapter) Wake(id string) func() { return a.wake(id) }

func (a *Adapter) HasHookSubscriber() bool {
	a.hooks.mu.Lock()
	defer a.hooks.mu.Unlock()
	return a.hooks.sub != nil
}

// BeforeTrustRename runs f before each trust write's final check (tests of
// a concurrent writer).
func (a *Adapter) BeforeTrustRename(f func()) { a.beforeRename = f }

// ParkRequest denies session id's open held request with the Claude
// Desktop park message, without markers (the live probe of a park).
func (a *Adapter) ParkRequest(ctx context.Context, id string) error {
	ps := a.hooks.open(id)
	if len(ps) == 0 {
		return execution.ErrNotFound
	}
	body, err := parkDecision()
	if err != nil {
		return err
	}
	return a.hooks.answer(ctx, id, ps[len(ps)-1].id, body)
}

// ParkMessage is the message a park denies a prompt with.
const ParkMessage = parkMessage

// BeforePark runs f before each park answers its prompt (tests of a
// prompt answered first).
func (a *Adapter) BeforePark(f func()) { a.beforePark = f }

// DesktopBlock is why session id can't move to Claude Desktop now ("": a
// handoff would run), read fresh.
func (a *Adapter) DesktopBlock(ctx context.Context, id string) (string, error) {
	s, err := a.read(ctx, id, true)
	if err != nil {
		return "", err
	}
	return a.desktopBlock(s), nil
}

// CheckDesktopHostWith is CheckDesktopHost with the machine stubbed: the
// Docker marker file, the systemd user manager's environment and the
// claude:// handler query (given the environment it runs with).
func CheckDesktopHostWith(platform string, environ []string, dockerenv string, manager []string, handler func(environ []string) bool) DesktopHost {
	return checkDesktopHost(context.Background(), platform, "", environ, hostProbe{
		dockerenv:       dockerenv,
		managerEnv:      func(context.Context, []string) []string { return manager },
		schemeHandler:   func(_ context.Context, environ []string) bool { return handler(environ) },
		windowsProtocol: func(context.Context) bool { return false },
	})
}

// HoldMove marks session id as being moved into Claude Desktop, as a
// handoff or Move now does, until the returned func runs.
func (a *Adapter) HoldMove(id string) func() { return a.markMoving(id) }

// HoldHandoff takes session id as a handoff, park or park check would
// until the returned func runs; false when one already runs.
func (a *Adapter) HoldHandoff(id string) (func(), bool) {
	if !a.claimHandoff(id) {
		return func() {}, false
	}
	return func() { a.releaseHandoff(id) }, true
}
