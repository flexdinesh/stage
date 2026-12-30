package coordinator

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// ReplyCap exposes replyCap to the external tests.
var ReplyCap = replyCap

const LaunchLimit = launchLimit

// HoldLane takes every turn of connection, so batch launches there queue
// until the returned func gives them back.
func (s *Service) HoldLane(connection int64) (release func()) {
	l := s.dispatches.lane(connection)
	var turns []chan struct{}
	for range launchLimit {
		turn := l.join()
		<-turn
		turns = append(turns, turn)
	}
	return func() {
		for _, turn := range turns {
			l.leave(turn)
		}
	}
}

// Stopping closes once StopDispatches began.
func (s *Service) Stopping() <-chan struct{} { return s.dispatches.quit }

// CountRefreshes calls count before each workspace inventory refresh.
func (s *Service) CountRefreshes(count func()) { s.workspaces = countedWorkspaces{s.workspaces, count} }

type countedWorkspaces struct {
	Workspaces
	count func()
}

func (w countedWorkspaces) RefreshInventory(ctx context.Context, connection int64) ([]execution.WorkspaceInfo, int, error) {
	w.count()
	return w.Workspaces.RefreshInventory(ctx, connection)
}
