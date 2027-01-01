package serve

import (
	"context"
	"errors"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// composeElevated runs approved commands on this machine and, over their
// worker channels, on the joined ones (ADR 0048).
func (rt *workRuntime) composeElevated(getenv func(string) string) {
	local := elevate.ForProfile(rt.local.Profile(), (&toolpath.Resolver{Getenv: getenv}).PATH)
	rt.elevated = &elevated.Service{Store: rt.store, Log: rt.logger, Notify: rt.notifier.Command, Tell: rt.tellSession,
		Host: func(machine int64) (elevate.Host, bool) {
			m, ok := rt.machines.Get(machine)
			switch {
			case !ok:
				return nil, false
			case machine == rt.machines.DefaultID():
				return local, true
			}
			return remote.Elevated{Hub: rt.channels, Machine: machine}, m.Online()
		}}
	rt.notifier.CommandID = rt.elevated.Marker
}

var errPaused = errors.New("the task is paused")

// tellSession gives task's session text in whichever way it takes one now.
// A finished task needs no message; a paused one would be resumed by it.
func (rt *workRuntime) tellSession(ctx context.Context, task int64, attempt int, id, text string) error {
	t, err := rt.store.GetTask(ctx, task)
	if err != nil {
		return err
	}
	if t.LaunchAttempt != attempt || t.CompletedAt != nil || t.ClosedAt != nil {
		return nil
	}
	if t.Pause != nil {
		return errPaused
	}
	for _, d := range []execution.Delivery{execution.DeliverySend, execution.DeliveryQueue, execution.DeliverySteer} {
		_, err = rt.eng.Coordinator.Send(ctx, task, execution.Message{Text: text, Delivery: d, RequestID: "stage-elevated:" + id}, nil)
		// Only a refusal leaves the next way open: anything else may have
		// arrived.
		var refused *db.ConflictError
		if !errors.As(err, &refused) {
			break
		}
	}
	return err
}
