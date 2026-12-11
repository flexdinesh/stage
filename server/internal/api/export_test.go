package api

import "time"

// SetStreamPing overrides the event stream ping interval; the returned func restores it.
func SetStreamPing(d time.Duration) func() {
	old := streamPing
	streamPing = d
	return func() { streamPing = old }
}

// WorkerInstall is workerInstall: the pinned worker install command.
var WorkerInstall = workerInstall
