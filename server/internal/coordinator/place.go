package coordinator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/flexdinesh/stage/server/internal/db"
)

// Auto machine (ADR 0040, docs/execution.md "Auto machine"): an Auto task is
// placed when it starts, on the machine with the fewest runs among those that
// can run it and are not busy. Its harness, model and options stay the
// user's.

// Fleet is what placing a task reads about machines.
type Fleet interface {
	// Candidates are the online machines with task t's harness and one
	// workspace of its project, on a connection use returns, and why each
	// other machine is not one.
	Candidates(ctx context.Context, t db.Task, use func(connections []int64) (db.Usable, error)) (can []Candidate, not []string, err error)
	// Fit is t's placement on c, or why its model or images do not fit there.
	Fit(ctx context.Context, t db.Task, c Candidate) (db.Placement, error)
	// Discovery tells an agent on machine that others can run project too
	// ("" when none can).
	Discovery(ctx context.Context, project, machine int64, cli string) string
}

// Candidate is a machine that may run a task.
type Candidate struct {
	Machine    int64
	Label      string
	Connection int64
	Workspace  string
	RunLimit   *int
	// Loaded says why the machine's load level reads busy ("": it does not).
	Loaded string
}

// Busy says why a machine is busy: at its run limit, or loaded ("": it is
// not busy). It is the one rule for Auto starts, clients and agents.
func Busy(runs int, limit *int, loaded string) string {
	if limit != nil && runs >= *limit {
		return fmt.Sprintf("%d of %d runs", runs, *limit)
	}
	return loaded
}

// SetFleet gives the coordinator the server's machines. Until then an Auto
// task waits.
func (s *Service) SetFleet(f Fleet) { s.fleet.Store(&f) }

// discovery is the launch text's line about project's other machines.
func (s *Service) discovery(ctx context.Context, project, machine int64) string {
	fleet := s.fleet.Load()
	if fleet == nil {
		return ""
	}
	return (*fleet).Discovery(ctx, project, machine, s.cliOn(machine))
}

// places keeps machines picked by launches that have not claimed yet, so
// parallel launches count each other.
type places struct {
	mu    sync.Mutex
	taken map[int64]int64 // task: machine
}

func (p *places) release(task int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.taken, task)
}

type rated struct {
	Candidate
	runs int
	busy string
}

// rate reads each candidate's runs and orders them: free machines first, then
// the fewest runs, then the one the task is planned on. The caller holds the
// lock.
func (s *Service) rate(ctx context.Context, t db.Task, from []Candidate) ([]rated, error) {
	out := make([]rated, 0, len(from))
	for _, c := range from {
		active, err := s.store.ActiveRunTasks(ctx, c.Machine)
		if err != nil {
			return nil, err
		}
		runs := len(active)
		for task, machine := range s.places.taken {
			if machine == c.Machine && !slices.Contains(active, task) {
				runs++
			}
		}
		out = append(out, rated{Candidate: c, runs: runs, busy: Busy(runs, c.RunLimit, c.Loaded)})
	}
	home := func(c rated) int {
		if c.Connection == t.Connection() {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b rated) int {
		if free := cmp.Compare(min(len(a.busy), 1), min(len(b.busy), 1)); free != 0 {
			return free
		}
		return cmp.Or(cmp.Compare(a.runs, b.runs), cmp.Compare(home(a), home(b)), cmp.Compare(a.Machine, b.Machine))
	})
	return out, nil
}

// take picks the best of from and holds it for t until release. With hold
// set it never picks a busy machine. The rated candidates come back too.
func (s *Service) take(ctx context.Context, t db.Task, from []Candidate, hold bool) (*Candidate, []rated, error) {
	s.places.mu.Lock()
	defer s.places.mu.Unlock()
	all, err := s.rate(ctx, t, from)
	if err != nil || len(all) == 0 || hold && all[0].busy != "" {
		return nil, all, err
	}
	if s.places.taken == nil {
		s.places.taken = map[int64]int64{}
	}
	s.places.taken[t.ID] = all[0].Machine
	return &all[0].Candidate, all, nil
}

// place moves Auto task t to the machine that runs it. release ends its hold
// on that machine, once the claim counts it or the launch gave up. A person's
// start takes a busy machine when no other is left; Stage's own waits.
func (s *Service) place(ctx context.Context, t db.Task, how launchMode) (_ db.Task, release func(), _ error) {
	release = func() { s.places.release(t.ID) }
	fleet := s.fleet.Load()
	if fleet == nil {
		return t, release, &db.ConflictError{Code: db.BlockNoMachine, Msg: "Stage is still starting."}
	}
	can, not, err := (*fleet).Candidates(ctx, t, func(ids []int64) (db.Usable, error) {
		return s.store.StartableConnections(ctx, t.ID, how.unattended, s.StartAccess, ids)
	})
	if err != nil {
		return t, release, err
	}
	for {
		c, all, err := s.take(ctx, t, can, how.unattended)
		if err != nil {
			return t, release, err
		}
		if c == nil {
			return t, release, s.unplaced(ctx, *fleet, t, all, not)
		}
		p, err := s.fit(ctx, *fleet, t, *c, how)
		if err == nil {
			placed, err := s.store.PlaceTask(ctx, t, p)
			return placed, release, err
		}
		if ctx.Err() != nil {
			return t, release, err
		}
		s.places.release(t.ID)
		can = slices.DeleteFunc(slices.Clone(can), func(x Candidate) bool { return x.Machine == c.Machine })
		not = append(not, c.Label+": "+reasonOf(err))
	}
}

// fit is t's placement on c, once c's harness answers and lists its
// workspaces.
func (s *Service) fit(ctx context.Context, fleet Fleet, t db.Task, c Candidate, how launchMode) (db.Placement, error) {
	a, err := s.conns.Adapter(c.Connection)
	if err != nil {
		return db.Placement{}, err
	}
	if h := a.Health(ctx); !h.Available {
		return db.Placement{}, errors.New(cmp.Or(h.Reason, "its harness does not answer"))
	}
	if err := how.inventory.refresh(ctx, c.Connection); err != nil {
		return db.Placement{}, err
	}
	return fleet.Fit(ctx, t, c)
}

// unplaced is why no machine takes t: the ones left are busy, or none can run
// it. A shared server names no machine, which some readers may not see.
func (s *Service) unplaced(ctx context.Context, fleet Fleet, t db.Task, busy []rated, not []string) error {
	personal, err := s.store.PersonalServer(ctx)
	if err != nil {
		return err
	}
	var why []string
	for _, c := range busy {
		if _, err := fleet.Fit(ctx, t, c.Candidate); err != nil {
			not = append(not, c.Label+": "+reasonOf(err))
			continue
		}
		why = append(why, c.Label+": "+c.busy)
	}
	out := &db.ConflictError{Code: db.BlockMachinesBusy, Msg: "All machines are busy."}
	if len(why) == 0 {
		out = &db.ConflictError{Code: db.BlockNoMachine, Msg: "No machine can run this task now."}
		why = not
	}
	if personal && len(why) > 0 {
		out.Msg = strings.TrimSuffix(out.Msg, ".") + " (" + strings.Join(why, "; ") + ")."
	}
	return out
}

func reasonOf(err error) string { return strings.TrimSuffix(err.Error(), ".") }
