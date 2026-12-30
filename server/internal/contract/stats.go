package contract

import "time"

// Stats is GET /api/stats: the work that finished and ran in a date range,
// counted by what it ran with. It is read from the records work leaves;
// nothing is stored for it.
type Stats struct {
	// Since is the first session or completion there is, whatever the range;
	// nil when there is none.
	Since *time.Time `json:"since"`
	// PullRequestsSince is the date of the first recorded pull request,
	// whatever the range; nil when none is recorded.
	PullRequestsSince *time.Time  `json:"pullRequestsSince"`
	Work              []StatsWork `json:"work"`
	Trees             []StatsTree `json:"trees"`
	// ClockSeconds is how long at least one task ran. RunSeconds counts
	// tasks running at once each on their own, so their sum can be more.
	ClockSeconds int64               `json:"clockSeconds"`
	PullRequests []StatsPullRequests `json:"pullRequests"`
}

// StatsRun is what a task or session ran with. Work without a session has
// only its project.
type StatsRun struct {
	ProjectID int64 `json:"projectId"`
	// Model is the harness's own model key ("" when it recorded none).
	Model     string  `json:"model"`
	MachineID *int64  `json:"machineId"`
	Harness   *string `json:"harness"`
}

// StatsWork counts the work of one StatsRun.
type StatsWork struct {
	StatsRun
	Tasks      int   `json:"tasks"`
	Sessions   int   `json:"sessions"`
	RunSeconds int64 `json:"runSeconds"`
}

// StatsTree is one finished tree: what its members ran with, each once.
type StatsTree struct {
	Runs []StatsRun `json:"runs"`
}

// StatsPullRequests counts a repository's pull requests in one state (nil:
// none recorded).
type StatsPullRequests struct {
	Repo  string  `json:"repo"`
	State *string `json:"state"`
	Count int     `json:"count"`
}

// StatsPullRequest is one recorded pull request. At is when its task was
// completed (else when it was recorded).
type StatsPullRequest struct {
	URL       string    `json:"url"`
	Repo      string    `json:"repo"`
	State     *string   `json:"state"`
	At        time.Time `json:"at"`
	TaskID    int64     `json:"taskId"`
	TaskTitle string    `json:"taskTitle"`
	Branch    *string   `json:"branch"`
}

// StatsPullRequestPage is GET /api/stats/pull-requests, newest first.
type StatsPullRequestPage struct {
	PullRequests []StatsPullRequest `json:"pullRequests"`
	// Total counts every match, past the limit too.
	Total int `json:"total"`
}
