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
