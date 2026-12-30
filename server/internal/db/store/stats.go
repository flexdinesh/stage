package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	Stats                = contract.Stats
	StatsRun             = contract.StatsRun
	StatsWork            = contract.StatsWork
	StatsTree            = contract.StatsTree
	StatsPullRequests    = contract.StatsPullRequests
	StatsPullRequest     = contract.StatsPullRequest
	StatsPullRequestPage = contract.StatsPullRequestPage
)

// StatsFilter picks the work to count: From inclusive, To exclusive.
type StatsFilter struct {
	Viewer    *WorkViewer
	ProjectID *int64
	From, To  time.Time
	// Requested reads the model each task asked for, never the one its
	// session reported (a session's own data is its initiator's on a shared
	// server).
	Requested bool
}

// StatsCount is how much work one run key did.
type StatsCount struct {
	Run   StatsRun
	Count int
}

// StatsSpan is one stretch a task ran for. It may start before the range and
// end after it; End is nil while it still runs.
type StatsSpan struct {
	Run   StatsRun
	Start time.Time
	End   *time.Time
}

// StatsMember is a finished tree's member.
type StatsMember struct {
	TreeID int64
	Run    StatsRun
}

// StatsPullRequestRow is what a task recorded about its pull requests: its
// work details, else what its result named.
type StatsPullRequestRow struct {
	TaskID       int64
	TaskTitle    string
	At           time.Time
	PullRequests []PullRequest // from its work details
	Branch       *string
	// Published is its newest published result's pull request.
	Published *string
	// Evidence is its accepted result, when that names a pull request and
	// nothing newer does.
	Evidence *AcceptedEvidence
}

// StatsReads reads what finished and ran, from the records work leaves.
type StatsReads interface {
	// Since is the first session or completion; the range is ignored.
	Since(ctx context.Context, f StatsFilter) (*time.Time, error)
	// Completed counts tasks completed in the range.
	Completed(ctx context.Context, f StatsFilter) ([]StatsCount, error)
	// Sessions counts sessions started in the range, past attempts included.
	Sessions(ctx context.Context, f StatsFilter) ([]StatsCount, error)
	// Spans is every stretch of running that touches the range.
	Spans(ctx context.Context, f StatsFilter) ([]StatsSpan, error)
	// TreeMembers is the members, with work, of trees that finished in the
	// range: every member completed or closed, at least one completed.
	TreeMembers(ctx context.Context, f StatsFilter) ([]StatsMember, error)
	// PullRequests is every task that recorded one; the range is ignored.
	PullRequests(ctx context.Context, f StatsFilter) ([]StatsPullRequestRow, error)
}
