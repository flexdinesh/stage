package contract

import "time"

// Tree is a DAG of tasks (docs/api.md "Trees").
type Tree struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	RunBy RunBy  `json:"runBy"`
	// Review: the members' review policy unless a task sets its own.
	Review Review     `json:"review"`
	Status TreeStatus `json:"status"`
	// FinishedAt: when it was completed or closed (nil while open);
	// FinishedBy and FinishReason say who and why.
	FinishedAt   *time.Time `json:"finishedAt"`
	FinishedBy   *By        `json:"finishedBy"`
	FinishReason *string    `json:"finishReason"`
	// ArchivedAt: hidden from default lists (nil: not archived).
	ArchivedAt *time.Time `json:"archivedAt"`
	// PausedAt: nothing new of the tree starts while set (ADR 0042).
	PausedAt  *time.Time `json:"pausedAt"`
	PausedBy  *By        `json:"pausedBy"`
	CreatedAt time.Time  `json:"createdAt"`
	CreatedBy int64      `json:"createdBy"` // user who created it
	// SourceMachineID: the machine whose agent gateway forwarded the create
	// (nil: not through a gateway).
	SourceMachineID *int64    `json:"sourceMachineId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Deletable: no recorded work, including from members that left.
	Deletable         bool      `json:"deletable"`
	JournalActivityAt time.Time `json:"-"`
	WorkScopeFields
}

// TreeEdge: TaskID needs NeedID.
type TreeEdge struct {
	TaskID int64 `json:"taskId"`
	NeedID int64 `json:"needId"`
}

// TreeTimes: StartedAt is the first member launch (nil before any);
// LastActivityAt includes tree, member, session and journal activity.
// ListTrees orders by it.
type TreeTimes struct {
	StartedAt      *time.Time `json:"startedAt"`
	LastActivityAt time.Time  `json:"lastActivityAt"`
}

// TreeCounts counts a tree's members by status (ADR 0031); Blocked and
// Ready split backlog by readiness.
type TreeCounts struct {
	Total      int `json:"total"`
	Backlog    int `json:"backlog"`
	Blocked    int `json:"blocked"`
	Ready      int `json:"ready"`
	Running    int `json:"running"`
	NeedsInput int `json:"needsInput"`
	ToReview   int `json:"toReview"`
	Failed     int `json:"failed"`
	Paused     int `json:"paused"`
	Completed  int `json:"completed"`
	Closed     int `json:"closed"`
}

// TreeSummary is a tree list row with its member roll-up.
type TreeSummary struct {
	Tree
	TreeTimes
	Counts   TreeCounts `json:"counts"`
	Levels   int        `json:"levels"`
	Projects []string   `json:"projects"` // member project titles, sorted
	// ProjectRefs: member projects with their ids, sorted by title then id
	// (the list row links each project).
	ProjectRefs []ProjectRef `json:"projectRefs"`
	// Harnesses: member tasks' harness kinds, sorted (the list row's harness marks).
	Harnesses []string `json:"harnesses"`
	// ConnectionIDs: member tasks' harness connections, ascending (the list
	// row names their machines).
	ConnectionIDs []int64 `json:"connectionIds"`
	// RecentConnectionIDs: ConnectionIDs with the latest member or session
	// activity first (the list row names that one's machine).
	RecentConnectionIDs []int64 `json:"recentConnectionIds"`
	// CompletedAt: the latest completion or close once every member is
	// completed or closed (nil otherwise).
	CompletedAt *time.Time `json:"completedAt"`
}

// ProjectRef names a member project in a tree summary.
type ProjectRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// TreeMember is a task joining a tree with its needs (nil = keep current).
type TreeMember struct {
	TaskID int64   `json:"taskId"`
	Needs  []int64 `json:"needs"`
}
