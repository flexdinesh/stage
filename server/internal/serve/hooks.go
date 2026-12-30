package serve

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/release"
	"github.com/flexdinesh/stage/server/internal/workevent"
)

// wireHooks is the event fan-out: what each engine event wakes, and where
// producers record notifications. Hooks run after commit and only wake work;
// the notifier's Record runs inside the transaction of the change it notifies
// (docs/storage.md "Notification receipts"). It runs before the harnesses are
// composed (they install adapters) and before RecoverLaunching. The schedule
// runners take the recorder where each is built (newScheduleRunner,
// newAgentScheduleRunner).
func (rt *workRuntime) wireHooks() {
	eng, notifier, inbox := rt.eng, rt.notifier, rt.inbox
	releases, ready := rt.releases, rt.ready

	// The coordinator and runners follow the machine's adapters.
	rt.local.OnChange(func(old, next int64) {
		eng.ConnectionsChanged(old, next)
		rt.resyncRunners()
	})
	eng.Discovery.OnFullSync = rt.moved.Kick

	eng.Coordinator.OnTransition = func(ctx context.Context, c workevent.TaskChange) {
		releases.Each(func(r *release.Runner) { r.OnTransition(ctx, c) })
		ready.OnTransition(ctx, c)
		eng.Observe.Kick()
		inbox.Signal()
	}
	eng.Coordinator.OnAccepted = rt.kickTrees

	eng.Coordinator.Recorder = notifier.Record
	eng.Observe.Recorder = notifier.Record
	ready.Recorder = notifier.Record
}

// kickTrees reconciles tree members now (a tree changed, work was accepted).
func (rt *workRuntime) kickTrees() {
	rt.releases.Each(func(r *release.Runner) { r.Kick() })
	rt.ready.Kick()
}

// resyncRunners follows a change of the active connections on any machine.
func (rt *workRuntime) resyncRunners() {
	rt.releases.Resync()
	rt.schedules.Resync()
	rt.moved.Kick()
}

// workerSwitched follows an instance switch a worker reported.
func (rt *workRuntime) workerSwitched(machineID int64, sw db.Switch) {
	if !rt.channels.Presence(machineID).Online {
		return // the ready snapshot will wake sync and scheduling
	}
	rt.eng.ConnectionsChanged(sw.Old, sw.New)
	rt.resyncRunners()
}
