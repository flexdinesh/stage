package coordinator

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/flexdinesh/stage/server/internal/db"
)

// launchLimit is how many launches of batches (StartTasks, LaunchTasks) run
// at once on one connection. A single start does not wait for a turn.
const launchLimit = 4

// StartResult is one task's outcome in StartTasks.
type StartResult struct {
	TaskID int64
	Task   db.Task
	Err    error
}

// StartTasks starts ids for the caller: it claims each one now and
// dispatches the claimed ones in the background, so a started task is still
// launching. Results follow ids. A failure stops no other task, and a
// connection that does not answer holds up only its own.
func (s *Service) StartTasks(ctx context.Context, ids []int64) []StartResult {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), launchTimeout)
	defer cancel()
	how := launchMode{detail: "launch requested", inventory: s.newInventories()}
	out := make([]StartResult, len(ids))
	byConnection := map[int64][]*StartResult{}
	for i, id := range ids {
		t, err := s.store.GetTask(ctx, id)
		out[i] = StartResult{TaskID: id, Task: t, Err: err}
		if err == nil {
			byConnection[t.Connection()] = append(byConnection[t.Connection()], &out[i])
		}
	}
	var claims sync.WaitGroup
	for _, results := range byConnection {
		claims.Go(func() {
			for _, r := range results {
				r.Task, r.Err = s.startLater(ctx, r.TaskID, how)
				if errors.Is(r.Err, context.DeadlineExceeded) {
					r.Err = db.Conflict("The harness took too long to answer. Try again.")
				}
			}
		})
	}
	claims.Wait()
	return out
}

func (s *Service) startLater(ctx context.Context, id int64, how launchMode) (db.Task, error) {
	unlock := s.lock(id)
	defer unlock()
	t, _, err := s.claimLaunch(ctx, id, how)
	if err == nil {
		s.dispatchLater(ctx, t)
	}
	return t, err
}

// dispatchLater sends claimed task t once its connection has a turn free.
// ctx's values (who started it) outlive the request, its deadline does not.
// The caller holds the task's lock, so nothing sees the claim before it is
// marked pending.
func (s *Service) dispatchLater(ctx context.Context, t db.Task) {
	if !s.dispatches.begin(t.ID) {
		return // Stopping: the next server's recovery sends it.
	}
	ctx = context.WithoutCancel(ctx)
	lane := s.dispatches.lane(t.Connection())
	turn := lane.join()
	go func() {
		defer s.dispatches.running.Done()
		defer lane.leave(turn)
		select {
		case <-turn:
		case <-s.dispatches.quit:
		}
		if s.dispatches.stopped() {
			return
		}
		unlock := s.lock(t.ID)
		defer unlock()
		defer s.dispatches.end(t.ID)
		ctx, cancel := context.WithTimeout(ctx, launchTimeout)
		defer cancel()
		// Read again: a person can link a session while it waits.
		a, err := s.store.Attempt(ctx, t.ID, t.LaunchAttempt)
		if err == nil {
			_, err = s.dispatch(ctx, t, a)
		}
		if err != nil {
			s.log.Warn("launch", "task", t.ID, "err", err)
		}
	}()
}

// LaunchTasks is the release runner's unattended start of released tree
// members: on a server that authorizes starts each runs as its stored
// authorizer (#899). It launches up to launchLimit at once per connection,
// with one inventory refresh for all, calls done with each outcome (one call
// at a time), and returns once every launch it began has ended. It begins
// none after ctx is done.
func (s *Service) LaunchTasks(ctx context.Context, ids []int64, done func(id int64, err error)) {
	how := launchMode{detail: "launch requested", automatic: true, unattended: true, inventory: s.newInventories()}
	var running sync.WaitGroup
	defer running.Wait()
	var reporting sync.Mutex
	report := func(id int64, err error) {
		reporting.Lock()
		defer reporting.Unlock()
		done(id, err)
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		t, err := s.store.GetTask(ctx, id)
		if err != nil {
			report(id, err)
			continue
		}
		lane := s.dispatches.lane(t.Connection())
		turn := lane.join()
		select {
		case <-turn:
		case <-ctx.Done():
			lane.leave(turn)
			return
		}
		running.Go(func() {
			defer lane.leave(turn)
			_, err := s.launch(ctx, id, how)
			report(id, err)
		})
	}
}

// WaitDispatches waits for the background dispatches begun so far.
func (s *Service) WaitDispatches() { s.dispatches.running.Wait() }

// StopDispatches ends background dispatch: it waits for the ones in flight
// (each bounded by launchTimeout) and leaves the others launching, for the
// next server's recovery to send.
func (s *Service) StopDispatches() {
	s.dispatches.stop()
	s.dispatches.running.Wait()
}

// dispatches tracks this process's background dispatches and each
// connection's lane.
type dispatches struct {
	running sync.WaitGroup
	quit    chan struct{} // closed once stopping

	mu      sync.Mutex
	halted  bool
	waiting map[int64]bool // tasks claimed here whose dispatch has not ended
	lanes   map[int64]*lane
}

func newDispatches() *dispatches {
	return &dispatches{quit: make(chan struct{}), waiting: map[int64]bool{}, lanes: map[int64]*lane{}}
}

// begin marks task id pending and counts its dispatch as running. Once
// stopping it returns false, and the task stays pending so that nothing else
// in this process sends it.
func (d *dispatches) begin(id int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.waiting[id] = true
	if !d.halted {
		d.running.Add(1)
	}
	return !d.halted
}

func (d *dispatches) end(id int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.waiting, id)
}

// pending: task id's background dispatch has not ended.
func (d *dispatches) pending(id int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.waiting[id]
}

func (d *dispatches) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.halted {
		d.halted = true
		close(d.quit)
	}
}

func (d *dispatches) stopped() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.halted
}

func (d *dispatches) lane(connection int64) *lane {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lanes[connection] == nil {
		d.lanes[connection] = &lane{}
	}
	return d.lanes[connection]
}

// lane gives a connection's launches their turns, in the order they joined.
type lane struct {
	mu      sync.Mutex
	running int
	waiting []chan struct{}
}

// join asks for a turn: the channel closes when it comes.
func (l *lane) join() chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	turn := make(chan struct{})
	if l.running < launchLimit {
		l.running++
		close(turn)
	} else {
		l.waiting = append(l.waiting, turn)
	}
	return turn
}

// leave ends a turn, or gives up one that has not come.
func (l *lane) leave(turn chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if i := slices.Index(l.waiting, turn); i >= 0 {
		l.waiting = slices.Delete(l.waiting, i, i+1)
		return
	}
	if len(l.waiting) == 0 {
		l.running--
		return
	}
	close(l.waiting[0])
	l.waiting = l.waiting[1:]
}

// inventories refreshes each connection's workspaces once for a batch, when
// its first authorized launch needs them.
type inventories struct {
	workspaces Workspaces
	mu         sync.Mutex
	reads      map[int64]func() error
}

func (s *Service) newInventories() *inventories {
	return &inventories{workspaces: s.workspaces, reads: map[int64]func() error{}}
}

func (i *inventories) refresh(ctx context.Context, connection int64) error {
	i.mu.Lock()
	read, ok := i.reads[connection]
	if !ok {
		read = sync.OnceValue(func() error {
			_, _, err := i.workspaces.RefreshInventory(ctx, connection)
			return err
		})
		i.reads[connection] = read
	}
	i.mu.Unlock()
	return read()
}
