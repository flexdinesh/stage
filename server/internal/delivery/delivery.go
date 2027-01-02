// Package delivery is how the main server brings what it keeps for a machine's
// agents there (docs/adr/0052-shared-instructions.md): one delivery per machine
// at a time, always the whole wanted state, and again until the machine has it.
// instructions and skills share it.
package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Statuses of a machine.
const (
	// StatusUpdated: the machine has what its owner asked for, apart from
	// what it says Stage leaves alone.
	StatusUpdated = "updated"
	// StatusPending: it is connected and has not answered yet.
	StatusPending = "pending"
	// StatusFailed: it could not write a file, or did not answer.
	StatusFailed = "failed"
	// StatusOffline: it catches up when it is back.
	StatusOffline = "offline"
	// StatusWorkerOutdated: its Stage is older than this.
	StatusWorkerOutdated = "worker_outdated"
)

// Hub is the worker channel (workerchan.Hub).
type Hub interface {
	Advertisement(machineID int64) (*workerchan.Ready, string)
	CallRequiringKind(ctx context.Context, machineID int64, kind, requiredKind string, body any, timeout time.Duration) (json.RawMessage, error)
	CallRequiringKindWith(ctx context.Context, machineID int64, kind, requiredKind string, body any, timeout time.Duration, callback workerchan.Callback) (json.RawMessage, error)
	OnReady(fn func(machineID int64))
}

// Reported is what worker machine said last. Without it, status says why:
// offline, or older than kind.
func Reported(hub Hub, machine int64, kind string) (files *workerchan.AgentFiles, status string) {
	ready, _ := hub.Advertisement(machine)
	switch {
	case ready == nil:
		return nil, StatusOffline
	case !slices.Contains(ready.ChannelKinds, kind):
		return nil, StatusWorkerOutdated
	case ready.AgentFiles == nil:
		return &workerchan.AgentFiles{}, ""
	}
	return ready.AgentFiles, ""
}

// ErrNoFiles: the main server keeps no files on its own machine.
var ErrNoFiles = errors.New("this server keeps no agents' files")

// Missed is a machine's status after a call to it failed with err. Not ok: err
// is the main server's own.
func Missed(err error) (status, reason string, ok bool) {
	var re *workerchan.RemoteError
	switch {
	case errors.Is(err, workerchan.ErrReplyTimeout), errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrNoFiles), errors.As(err, &re):
		return StatusFailed, err.Error(), true
	case errors.Is(err, workerchan.ErrOffline), errors.Is(err, workerchan.ErrNegotiating), errors.Is(err, workerchan.ErrLostReply):
		return StatusOffline, "", true
	}
	return "", "", false
}

// Lanes has one delivery per machine at a time, so an older state never lands
// after a newer one. The zero value is ready.
type Lanes struct {
	mu       sync.Mutex
	machines map[int64]*sync.Mutex
}

// Lock takes machine's lane.
func (l *Lanes) Lock(machine int64) (unlock func()) {
	l.mu.Lock()
	lane := l.machines[machine]
	if lane == nil {
		lane = &sync.Mutex{}
		if l.machines == nil {
			l.machines = map[int64]*sync.Mutex{}
		}
		l.machines[machine] = lane
	}
	l.mu.Unlock()
	lane.Lock()
	return lane.Unlock
}

// Last is what each machine last answered, to show while it is away. Another
// owner never sees it. The zero value is ready.
type Last[T any] struct {
	mu   sync.Mutex
	said map[int64]answer[T]
}

type answer[T any] struct {
	owner int64
	items []T
}

// Set keeps what owner's machine answered.
func (l *Last[T]) Set(machine, owner int64, items []T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.said == nil {
		l.said = map[int64]answer[T]{}
	}
	l.said[machine] = answer[T]{owner, items}
}

// Get is it, and empty before the first answer since the server started.
func (l *Last[T]) Get(machine, owner int64) []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.said[machine]; a.owner == owner && a.items != nil {
		return a.items
	}
	return []T{}
}

// Watch runs reconcile for each of machines now and every interval until ctx
// ends.
func Watch(ctx context.Context, every time.Duration, machines func(context.Context) []int64, reconcile func(context.Context, int64)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		var wg sync.WaitGroup
		for _, id := range machines(ctx) {
			wg.Go(func() { reconcile(ctx, id) })
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
