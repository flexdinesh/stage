package contract

import "time"

// Work details (ADR 0039): where a task's work lives, as an agent or a
// person recorded it. Optional, latest wins, and verified by no one.

// PullRequestState is a pull request's state as recorded; "" is unknown.
type PullRequestState string

const (
	PullRequestDraft  PullRequestState = "draft"
	PullRequestOpen   PullRequestState = "open"
	PullRequestMerged PullRequestState = "merged"
	PullRequestClosed PullRequestState = "closed"
)

// PullRequestStates are the states a caller may record.
var PullRequestStates = []PullRequestState{PullRequestDraft, PullRequestOpen, PullRequestMerged, PullRequestClosed}

type PullRequest struct {
	URL   string           `json:"url"`
	State PullRequestState `json:"state,omitempty"`
}

// WorkDetails is a task's recorded work details. UpdatedBy is nil for
// details read from a result published before they existed.
type WorkDetails struct {
	PullRequests []PullRequest `json:"pullRequests"`
	Branch       *string       `json:"branch,omitempty"`
	Commit       *string       `json:"commit,omitempty"`
	// Worktree is shown only to the account that recorded it on a shared
	// server.
	Worktree  *string      `json:"worktree,omitempty"`
	Links     []ReportLink `json:"links"`
	UpdatedAt time.Time    `json:"updatedAt"`
	UpdatedBy *By          `json:"updatedBy"`

	// WorktreeUserID is the account that recorded Worktree.
	WorktreeUserID *int64 `json:"-"`
}

// WorkDetailsInput changes work details. A nil field keeps its value and an
// empty string clears it. Pull requests are added or updated by URL (no
// state keeps the recorded one) and links by label; Replace makes each
// given list exactly the stored one.
type WorkDetailsInput struct {
	PullRequests []PullRequest `json:"pullRequests"`
	Branch       *string       `json:"branch,omitempty"`
	Commit       *string       `json:"commit,omitempty"`
	Worktree     *string       `json:"worktree,omitempty"`
	Links        []ReportLink  `json:"links"`
	Replace      bool          `json:"replace,omitempty"`
}
