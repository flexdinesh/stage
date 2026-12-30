package db

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Stats (docs/api/stats.md): how much work finished and ran in a date range,
// by what it ran with. Every number is read from records work already
// leaves, over the work ctx's viewer sees.

type (
	Stats                = store.Stats
	StatsRun             = store.StatsRun
	StatsWork            = store.StatsWork
	StatsTree            = store.StatsTree
	StatsPullRequests    = store.StatsPullRequests
	StatsPullRequest     = store.StatsPullRequest
	StatsPullRequestPage = store.StatsPullRequestPage
)

// StatsQuery picks the work to count. From is inclusive (zero: from the
// start), To exclusive (zero, or later than now: until now).
type StatsQuery struct {
	ProjectID *int64
	From, To  time.Time
}

// statsFilter is q as ctx's viewer may ask it at now, checking the viewer's
// scope still holds.
func statsFilter(ctx context.Context, tx store.Tx, q StatsQuery, now time.Time) (store.StatsFilter, error) {
	f := store.StatsFilter{Viewer: viewerFilter(ctx), ProjectID: q.ProjectID, From: q.From, To: q.To}
	if f.To.IsZero() || f.To.After(now) {
		f.To = now
	}
	if v, ok := WorkViewerFrom(ctx); ok {
		if _, err := currentScope(ctx, tx, v); err != nil {
			return f, err
		}
	}
	_, scoped, err := liveScoped(ctx, tx)
	f.Requested = scoped
	return f, err
}

// Stats counts the work that finished and ran in q's range.
func (s *Store) Stats(ctx context.Context, q StatsQuery) (Stats, error) {
	return read(ctx, s, func(tx store.Tx) (Stats, error) {
		f, err := statsFilter(ctx, tx, q, time.Now().UTC())
		if err != nil {
			return Stats{}, err
		}
		out := Stats{Trees: []StatsTree{}, PullRequests: []StatsPullRequests{}}
		r := tx.Stats()
		if out.Since, err = r.Since(ctx, f); err != nil {
			return Stats{}, err
		}
		work := statsWork{}
		tasks, err := r.Completed(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		for _, c := range tasks {
			work.of(c.Run).Tasks += c.Count
		}
		sessions, err := r.Sessions(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		for _, c := range sessions {
			work.of(c.Run).Sessions += c.Count
		}
		spans, err := r.Spans(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		out.ClockSeconds = work.run(spans, f.From, f.To)
		out.Work = work.list()
		members, err := r.TreeMembers(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		for i, m := range members {
			if i == 0 || members[i-1].TreeID != m.TreeID {
				out.Trees = append(out.Trees, StatsTree{})
			}
			t := &out.Trees[len(out.Trees)-1]
			t.Runs = append(t.Runs, m.Run)
		}
		rows, err := r.PullRequests(ctx, f)
		if err != nil {
			return Stats{}, err
		}
		type key struct{ repo, state string }
		count := map[key]int{}
		for _, p := range statsPullRequests(rows) {
			if out.PullRequestsSince == nil || p.At.Before(*out.PullRequestsSince) {
				out.PullRequestsSince = &p.At
			}
			if inStats(p.At, f) {
				count[key{p.Repo, statePtrText(p.State)}]++
			}
		}
		for k, n := range count {
			c := StatsPullRequests{Repo: k.repo, Count: n}
			if k.state != "" {
				c.State = &k.state
			}
			out.PullRequests = append(out.PullRequests, c)
		}
		slices.SortFunc(out.PullRequests, func(a, b StatsPullRequests) int {
			return cmp.Or(cmp.Compare(b.Count, a.Count), strings.Compare(a.Repo, b.Repo), strings.Compare(statePtrText(a.State), statePtrText(b.State)))
		})
		return out, nil
	})
}

// StatsPullRequests lists the pull requests q's range counts, newest first:
// repo ("" any) and state (nil any, "" none recorded) narrow them.
func (s *Store) StatsPullRequests(ctx context.Context, q StatsQuery, repo string, state *string, limit int) (StatsPullRequestPage, error) {
	if err := validPage("", limit); err != nil {
		return StatsPullRequestPage{}, err
	}
	return read(ctx, s, func(tx store.Tx) (StatsPullRequestPage, error) {
		out := StatsPullRequestPage{PullRequests: []StatsPullRequest{}}
		f, err := statsFilter(ctx, tx, q, time.Now().UTC())
		if err != nil {
			return out, err
		}
		rows, err := tx.Stats().PullRequests(ctx, f)
		if err != nil {
			return out, err
		}
		for _, p := range statsPullRequests(rows) {
			if inStats(p.At, f) && (repo == "" || p.Repo == repo) && (state == nil || statePtrText(p.State) == *state) {
				out.PullRequests = append(out.PullRequests, p)
			}
		}
		slices.SortFunc(out.PullRequests, func(a, b StatsPullRequest) int {
			return cmp.Or(b.At.Compare(a.At), strings.Compare(b.URL, a.URL))
		})
		out.Total = len(out.PullRequests)
		out.PullRequests = out.PullRequests[:min(limit, out.Total)]
		return out, nil
	})
}

func inStats(at time.Time, f store.StatsFilter) bool { return !at.Before(f.From) && at.Before(f.To) }

func statePtrText(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// runKey is StatsRun by value (its pointers do not compare).
type runKey struct {
	project, machine int64
	model, harness   string
}

func keyOf(r StatsRun) runKey {
	k := runKey{project: r.ProjectID, model: r.Model}
	if r.MachineID != nil {
		k.machine = *r.MachineID
	}
	if r.Harness != nil {
		k.harness = *r.Harness
	}
	return k
}

type statsWork map[runKey]*StatsWork

func (w statsWork) of(r StatsRun) *StatsWork {
	k := keyOf(r)
	if w[k] == nil {
		w[k] = &StatsWork{StatsRun: r}
	}
	return w[k]
}

func (w statsWork) list() []StatsWork {
	out := make([]StatsWork, 0, len(w))
	for _, v := range w {
		out = append(out, *v)
	}
	slices.SortFunc(out, func(a, b StatsWork) int {
		x, y := keyOf(a.StatsRun), keyOf(b.StatsRun)
		return cmp.Or(cmp.Compare(x.project, y.project), strings.Compare(x.model, y.model), cmp.Compare(x.machine, y.machine), strings.Compare(x.harness, y.harness))
	})
	return out
}

// run adds each span's time between from and to to its run, and returns how
// long at least one of them ran. spans are in start order.
func (w statsWork) run(spans []store.StatsSpan, from, to time.Time) int64 {
	total := map[runKey]time.Duration{}
	var clock time.Duration
	covered := from
	for _, s := range spans {
		start, end := s.Start, to
		if start.Before(from) {
			start = from
		}
		if s.End != nil && s.End.Before(to) {
			end = *s.End
		}
		if !end.After(start) {
			continue
		}
		w.of(s.Run)
		total[keyOf(s.Run)] += end.Sub(start)
		if start.Before(covered) {
			start = covered
		}
		if end.After(start) {
			clock += end.Sub(start)
			covered = end
		}
	}
	for k, d := range total {
		w[k].RunSeconds = int64(d.Round(time.Second) / time.Second)
	}
	return int64(clock.Round(time.Second) / time.Second)
}

// pullRequestRepo is the repository a pull request URL names (owner/repo),
// else the URL without its scheme and last part.
func pullRequestRepo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if m := pullRequestPath.FindStringSubmatch(u.Path); m != nil {
		return m[1]
	}
	path := u.Path[:max(0, strings.LastIndex(u.Path, "/"))]
	return u.Host + path
}

// statsPullRequests are the pull requests rows recorded, each URL once: from
// the first task that finished with it, in the state recorded last.
func statsPullRequests(rows []store.StatsPullRequestRow) []StatsPullRequest {
	at := map[string]int{}
	seen := map[string]time.Time{}
	out := []StatsPullRequest{}
	for _, r := range rows {
		prs := r.PullRequests
		switch {
		case r.Published != nil:
			prs = []PullRequest{{URL: *r.Published}}
		case r.Evidence != nil:
			if shared := SharedResult(Acceptance{Evidence: *r.Evidence}); shared != nil && shared.PRURL != nil {
				prs = []PullRequest{{URL: *shared.PRURL}}
			}
		}
		for _, pr := range prs {
			p := StatsPullRequest{URL: pr.URL, Repo: pullRequestRepo(pr.URL), At: r.At, TaskID: r.TaskID, TaskTitle: r.TaskTitle, Branch: r.Branch}
			if pr.State != "" {
				state := string(pr.State)
				p.State = &state
			}
			key := strings.TrimRight(pr.URL, "/")
			i, ok := at[key]
			if !ok {
				at[key], seen[key] = len(out), r.At
				out = append(out, p)
				continue
			}
			state := out[i].State
			if p.State != nil && (state == nil || !r.At.Before(seen[key])) {
				state, seen[key] = p.State, r.At
			}
			if p.At.Before(out[i].At) {
				out[i] = p
			}
			out[i].State = state
		}
	}
	return out
}
