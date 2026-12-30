package db

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Work details (ADR 0039, docs/storage.md "Work details"): where a task's
// work lives, recorded by an agent or a person at any time, after completion
// too. Like a note they change no state, so a finished task accepts them.

type (
	WorkDetails      = store.WorkDetails
	WorkDetailsInput = store.WorkDetailsInput
	PullRequest      = store.PullRequest
)

const pullRequestsMax = 20

// SetWorkDetails merges in into task id's work details. A field it cannot
// record is refused by name.
func (s *Store) SetWorkDetails(ctx context.Context, id int64, in WorkDetailsInput) (WorkDetails, error) {
	return write(ctx, s, func(tx store.Tx) (WorkDetails, error) {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return WorkDetails{}, err
		}
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return WorkDetails{}, err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return WorkDetails{}, err
		}
		if err := putWorkDetails(ctx, tx, t, in, nil, true); err != nil {
			return WorkDetails{}, err
		}
		found, err := workDetailsFor(ctx, tx, []Task{t})
		if err != nil {
			return WorkDetails{}, err
		}
		if d := found[id]; d != nil {
			return *d, nil
		}
		return WorkDetails{PullRequests: []PullRequest{}, Links: []ReportLink{}}, nil
	})
}

// WorkDetails are the work details of ts that have any, as ctx's viewer may
// read them (one read; callers have already authorized the tasks).
func (s *Store) WorkDetails(ctx context.Context, ts []Task) (map[int64]*WorkDetails, error) {
	return read(ctx, s, func(tx store.Tx) (map[int64]*WorkDetails, error) { return workDetailsFor(ctx, tx, ts) })
}

// workDetailsFor reads ts' details. On a shared server a worktree path is
// left out for everyone but the account that recorded it.
func workDetailsFor(ctx context.Context, tx store.Tx, ts []Task) (map[int64]*WorkDetails, error) {
	out, err := storedWorkDetails(ctx, tx, ts)
	if err != nil {
		return nil, err
	}
	v, scoped, err := liveScoped(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, d := range out {
		if scoped && (d.WorktreeUserID == nil || *d.WorktreeUserID != v.AccountID) {
			d.Worktree = nil
		}
	}
	return out, nil
}

// storedWorkDetails reads ts' rows; a task without one has what its result
// named before work details existed.
func storedWorkDetails(ctx context.Context, tx store.Tx, ts []Task) (map[int64]*WorkDetails, error) {
	ids := make([]int64, len(ts))
	for i, t := range ts {
		ids[i] = t.ID
	}
	rows, err := tx.WorkDetails().For(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*WorkDetails, len(ts))
	rest := []int64{}
	for _, t := range ts {
		if d, ok := rows[t.ID]; ok {
			out[t.ID] = &d
		} else {
			rest = append(rest, t.ID)
		}
	}
	published, err := tx.Publications().LatestFor(ctx, rest)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		if out[t.ID] != nil {
			continue
		}
		var r *PublishedResult
		if p, ok := published[t.ID]; ok {
			r = PublicationResult(p)
		} else if t.AcceptanceID != nil {
			as, err := tx.Acceptances().List(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			if i := slices.IndexFunc(as, func(a Acceptance) bool { return a.ID == *t.AcceptanceID }); i >= 0 {
				r = SharedResult(as[i])
			}
		}
		if r == nil || r.PRURL == nil && r.Commit == nil && len(r.Links) == 0 {
			continue
		}
		d := &WorkDetails{PullRequests: []PullRequest{}, Commit: r.Commit, Links: append([]ReportLink{}, r.Links...), UpdatedAt: r.PublishedAt}
		if r.PRURL != nil {
			d.PullRequests = append(d.PullRequests, PullRequest{URL: *r.PRURL})
		}
		out[t.ID] = d
	}
	return out, nil
}

// putWorkDetails merges in into t's details in the caller's write (which
// holds the task lock) and stores them when that changes anything. strict
// refuses a field it cannot record; otherwise (a report, whose evidence keeps
// what it named) the field is left out. private are session URLs a shared
// server never shows.
func putWorkDetails(ctx context.Context, tx store.Tx, t Task, in WorkDetailsInput, private []string, strict bool) error {
	v, scoped, err := liveScoped(ctx, tx)
	if err != nil {
		return err
	}
	allowed := recordableURL
	if scoped {
		sessions, err := sessionURLs(ctx, tx, t)
		if err != nil {
			return err
		}
		private = append(slices.Clone(private), sessions...)
		allowed = func(raw string) (string, bool) { return shareableURL(raw, private) }
	}
	in, err = checkWorkDetails(in, allowed, strict)
	if err != nil {
		return err
	}
	found, err := storedWorkDetails(ctx, tx, []Task{t})
	if err != nil {
		return err
	}
	old := WorkDetails{PullRequests: []PullRequest{}, Links: []ReportLink{}}
	if d := found[t.ID]; d != nil {
		old = *d
	}
	next := mergeWorkDetails(old, in)
	if len(next.PullRequests) > pullRequestsMax || len(next.Links) > linksMax {
		if strict {
			return Invalid("at most %d pull requests and %d links", pullRequestsMax, linksMax)
		}
		next.PullRequests = next.PullRequests[:min(len(next.PullRequests), pullRequestsMax)]
		next.Links = next.Links[:min(len(next.Links), linksMax)]
	}
	if in.Worktree != nil {
		next.WorktreeUserID = nil
		switch {
		case next.Worktree == nil:
		case !scoped:
			user := ActingUser(ctx)
			next.WorktreeUserID = &user
		case v.AccountID > 0:
			next.WorktreeUserID = &v.AccountID
		}
	}
	if sameWorkDetails(old, next) {
		return nil
	}
	by := actingBy(ctx)
	next.UpdatedBy = &by
	return tx.WorkDetails().Put(ctx, t.ID, next)
}

// recordableURL is raw as an absolute http(s) URL without credentials. A
// local address is fine: only the owner reads it.
func recordableURL(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > refMaxBytes || !utf8.ValidString(raw) || strings.ContainsAny(raw, " \t\r\n\\") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return "", false
	}
	return raw, true
}

// checkWorkDetails trims and checks in's fields (see putWorkDetails).
func checkWorkDetails(in WorkDetailsInput, allowed func(string) (string, bool), strict bool) (WorkDetailsInput, error) {
	out := WorkDetailsInput{Replace: in.Replace}
	if in.PullRequests != nil {
		out.PullRequests = []PullRequest{}
	}
	for _, p := range in.PullRequests {
		if p.State != "" && !slices.Contains(contract.PullRequestStates, p.State) {
			return out, Invalid("pull request state must be draft, open, merged or closed")
		}
		u, ok := allowed(p.URL)
		if ok {
			out.PullRequests = append(out.PullRequests, PullRequest{URL: strings.TrimRight(u, "/"), State: p.State})
		} else if strict {
			return out, Invalid("pull request url must be a full http or https link without credentials, at most %d bytes (on a shared server, one everyone can open)", refMaxBytes)
		}
	}
	if in.Links != nil {
		out.Links = []ReportLink{}
	}
	for _, l := range in.Links {
		label := strings.TrimSpace(l.Label)
		u, ok := allowed(l.URL)
		if ok && label != "" && utf8.ValidString(label) && len(label) <= linkLabelMax {
			out.Links = append(out.Links, ReportLink{Label: label, URL: u})
		} else if strict {
			return out, Invalid("each link needs a label (at most %d bytes) and a full http or https url without credentials (on a shared server, one everyone can open)", linkLabelMax)
		}
	}
	text := func(name string, v *string, valid func(string) bool, rule string) (*string, error) {
		if v == nil {
			return nil, nil
		}
		s := strings.TrimSpace(*v)
		if s == "" || utf8.ValidString(s) && len(s) <= refMaxBytes && valid(s) {
			return &s, nil
		}
		if strict {
			return nil, Invalid("%s must be %s", name, rule)
		}
		return nil, nil
	}
	oneLine := func(s string) bool { return !strings.ContainsFunc(s, unicode.IsControl) }
	var err error
	if out.Branch, err = text("branch", in.Branch, func(s string) bool { return oneLine(s) && !strings.Contains(s, " ") }, "a branch name"); err != nil {
		return out, err
	}
	if out.Worktree, err = text("worktree", in.Worktree, oneLine, "a path"); err != nil {
		return out, err
	}
	if out.Commit, err = text("commit", in.Commit, commitPattern.MatchString, "a commit hash of 7 to 64 hex digits"); err != nil {
		return out, err
	}
	if out.Commit != nil {
		c := strings.ToLower(*out.Commit)
		out.Commit = &c
	}
	return out, nil
}

// mergeWorkDetails is d with checked in applied.
func mergeWorkDetails(d WorkDetails, in WorkDetailsInput) WorkDetails {
	d.PullRequests, d.Links = slices.Clone(d.PullRequests), slices.Clone(d.Links)
	if in.Replace && in.PullRequests != nil {
		d.PullRequests = []PullRequest{}
	}
	for _, p := range in.PullRequests {
		i := slices.IndexFunc(d.PullRequests, func(o PullRequest) bool { return o.URL == p.URL })
		if i < 0 {
			d.PullRequests = append(d.PullRequests, p)
		} else if p.State != "" {
			d.PullRequests[i].State = p.State
		}
	}
	if in.Replace && in.Links != nil {
		d.Links = []ReportLink{}
	}
	for _, l := range in.Links {
		i := slices.IndexFunc(d.Links, func(o ReportLink) bool { return strings.EqualFold(o.Label, l.Label) })
		if i < 0 {
			d.Links = append(d.Links, l)
		} else {
			d.Links[i] = l
		}
	}
	if in.Branch != nil {
		d.Branch = nullIfEmpty(*in.Branch)
	}
	if in.Commit != nil {
		d.Commit = nullIfEmpty(*in.Commit)
	}
	if in.Worktree != nil {
		d.Worktree = nullIfEmpty(*in.Worktree)
	}
	return d
}

func sameWorkDetails(a, b WorkDetails) bool {
	return slices.Equal(a.PullRequests, b.PullRequests) && slices.Equal(a.Links, b.Links) &&
		equalPtr(a.Branch, b.Branch) && equalPtr(a.Commit, b.Commit) && equalPtr(a.Worktree, b.Worktree)
}

// reportWork is what report in names as work details.
func reportWork(in ReportInput) WorkDetailsInput {
	out := WorkDetailsInput{Branch: in.Branch, Commit: in.Commit, Worktree: in.Worktree, Links: in.Links}
	if in.PRURL != nil && strings.TrimSpace(*in.PRURL) != "" {
		out.PullRequests = []PullRequest{{URL: *in.PRURL, State: in.PRState}}
	}
	return out
}

// addWorkEvidence fills e from t's recorded work details: an accepted result
// names one pull request (the newest not closed), and the others as links.
func addWorkEvidence(ctx context.Context, tx store.Tx, id int64, e *AcceptedEvidence) error {
	rows, err := tx.WorkDetails().For(ctx, []int64{id})
	if err != nil {
		return err
	}
	d, ok := rows[id]
	if !ok {
		return nil
	}
	if d.Branch != nil {
		e.Branch, e.ReportedBranch = d.Branch, d.Branch
	}
	if d.Worktree != nil {
		e.WorktreePath = d.Worktree
	}
	e.Commit = d.Commit
	main := len(d.PullRequests) - 1
	for i, p := range d.PullRequests {
		if p.State != contract.PullRequestClosed {
			main = i
		}
	}
	e.Links = d.Links
	for i, p := range d.PullRequests {
		if i == main {
			e.PRURL = &p.URL
		} else {
			e.Links = addLinks(e.Links, []ReportLink{{Label: pullRequestLabel(p.URL), URL: p.URL}})
		}
	}
	if len(e.Links) == 0 {
		e.Links = nil
	}
	return nil
}

// addLinks is links with each of more it lacks, at most linksMax.
func addLinks(links, more []ReportLink) []ReportLink {
	out := slices.Clone(links)
	for _, l := range more {
		if len(out) < linksMax && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

var pullRequestPath = regexp.MustCompile(`^/(.+?)/(?:-/merge_requests|pulls?|pull-requests)/(\d+)`)

// pullRequestLabel names a pull request URL: "Pull request owner/repo#9".
func pullRequestLabel(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		if m := pullRequestPath.FindStringSubmatch(u.Path); m != nil && len(m[1]) < linkLabelMax-40 {
			return "Pull request " + m[1] + "#" + m[2]
		}
	}
	return "Pull request"
}

// sessionURLs are the addresses of t's sessions, which a shared server shows
// to no one else.
func sessionURLs(ctx context.Context, tx store.Tx, t Task) ([]string, error) {
	sessions, err := tx.Tasks().Sessions(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range sessions {
		l := s.Observation.Links
		out = append(out, l.Web, l.Native)
	}
	if t.SessionIdentityID != nil {
		o, err := tx.Observations().Get(ctx, *t.SessionIdentityID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err == nil {
			out = append(out, o.Links.Web, o.Links.Native)
		}
	}
	return out, nil
}
