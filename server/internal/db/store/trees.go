package store

import (
	"context"
	"time"
)

// Tree is a DAG of tasks (docs/api.md "Trees").
type Tree struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	RunBy RunBy  `json:"runBy"`
	// Review: the members' review policy unless a task sets its own.
	Review Review     `json:"review"`
	Status TreeStatus `json:"status"`
	// ClosedAt: when it was marked done or archived (nil while open).
	ClosedAt  *time.Time `json:"closedAt"`
	CreatedAt time.Time  `json:"createdAt"`
	CreatedBy int64      `json:"createdBy"` // user who created it
	// SourceMachineID: the machine whose agent gateway forwarded the create
	// (nil: not through a gateway).
	SourceMachineID *int64    `json:"sourceMachineId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// Deletable: no recorded work, including from members that left.
	Deletable         bool      `json:"deletable"`
	JournalActivityAt time.Time `json:"-"`
}

// TreeEdge: TaskID needs NeedID.
type TreeEdge struct {
	TaskID int64 `json:"taskId"`
	NeedID int64 `json:"needId"`
}

// TreeView picks trees by lifecycle: active (open with a member not
// completed), done (marked done, or open with every member completed),
// archived, closed (done or archived), completed (open with every member
// completed), or all.
type TreeView string

const (
	TreeViewActive   TreeView = "active"
	TreeViewDone     TreeView = "done"
	TreeViewArchived  TreeView = "archived"
	TreeViewClosed    TreeView = "closed"
	TreeViewCompleted TreeView = "completed"
	TreeViewAll       TreeView = "all"
)

// TreeViews are the valid tree views.
var TreeViews = []string{string(TreeViewActive), string(TreeViewDone), string(TreeViewArchived), string(TreeViewClosed), string(TreeViewCompleted), string(TreeViewAll)}

// TreeFilter selects trees: View ("" = active); with active, open trees
// completed at or after CompletedFrom are listed too.
type TreeFilter struct {
	View          TreeView
	CompletedFrom *time.Time
	ProjectID     *int64 // a member is in this project
	// CompletedBefore: the tree's completion (its members' newest
	// acceptance) is before this.
	CompletedBefore *time.Time
	// Sort: SortCreated ("", created_at DESC) or SortCompleted (the
	// members' newest acceptance DESC); then id DESC.
	Sort ListSort
	// After: only rows after this tree in the sort order (keyset paging).
	After *int64
	// Limit: at most this many rows (0: no limit).
	Limit int
}

// NeedInfo is a need's tree and title.
type NeedInfo struct {
	ID     int64
	TreeID *int64
	Title  string
}

// NeedsState is what a needs change checks.
type NeedsState struct {
	State  TaskState
	TreeID *int64
}

// Trees is the task tree repository (trees, membership and needs).
type Trees interface {
	// Lock locks the tree rows ids until the unit of work ends, on engines
	// with row locks (Postgres FOR NO KEY UPDATE, ascending id; a missing row
	// is skipped). SQLite's single writer already serializes writes: no-op.
	// Take locks in the order of docs/storage.md "Transactions and locking":
	// machine, connection, tree, task, schedule.
	Lock(ctx context.Context, ids ...int64) error
	Insert(ctx context.Context, title string, runBy RunBy, review Review, createdBy int64, sourceMachine *int64) (int64, error)
	Get(ctx context.Context, id int64) (Tree, error)
	// List orders by f.Sort, newest first (then id DESC).
	List(ctx context.Context, f TreeFilter) ([]Tree, error)
	// Count counts List's rows for f, ignoring After and Limit.
	Count(ctx context.Context, f TreeFilter) (int, error)
	Exists(ctx context.Context, id int64) (bool, error)
	// Status is the tree's status (ErrNotFound).
	Status(ctx context.Context, id int64) (TreeStatus, error)
	// Members are the trees' tasks, by id.
	Members(ctx context.Context, trees []int64) ([]Task, error)
	// Edges are the needs of the trees' members.
	Edges(ctx context.Context, trees []int64) ([]TreeEdge, error)
	// Events are the members' newest task events, newest first.
	Events(ctx context.Context, id int64, limit int) ([]TaskEvent, error)
	// Config is the tree's title, run-by and review (ErrNotFound).
	Config(ctx context.Context, id int64) (string, RunBy, Review, error)
	// Update sets the title, run-by and review when set, and updated_at.
	Update(ctx context.Context, id int64, title Optional[string], runBy Optional[RunBy], review Optional[Review]) error
	SetStatus(ctx context.Context, id int64, status TreeStatus) error
	// MarkRecordedWork protects the tree from deletion and, with touched,
	// sets its updated_at.
	MarkRecordedWork(ctx context.Context, id int64, touched *time.Time) error
	// BumpMembership counts a membership change in each tree: revision + 1,
	// updated_at now, recorded work when work is set.
	BumpMembership(ctx context.Context, trees []int64, work bool) error
	// ArchiveIfEmpty archives the tree, closed now, when it has no members
	// (false: it has).
	ArchiveIfEmpty(ctx context.Context, id int64) (bool, error)
	// ActiveMember is the tree's first member launching, running or
	// needing input (ErrNotFound: none).
	ActiveMember(ctx context.Context, id int64) (int64, TaskState, error)
	// ActiveTask is the task when launching, running or needing input
	// (ErrNotFound otherwise).
	ActiveTask(ctx context.Context, taskID int64) (int64, TaskState, error)
	RecordedWork(ctx context.Context, id int64) (bool, error)
	// FirstStarted is the lowest member id with notes or execution history.
	FirstStarted(ctx context.Context, id int64) (*int64, error)
	DeleteMembers(ctx context.Context, id int64) error
	Delete(ctx context.Context, id int64) error
	// MemberIDs are the tree's tasks, by id.
	MemberIDs(ctx context.Context, id int64) ([]int64, error)
	// DropMemberNeeds removes the members' needs and returns them, by task
	// then need.
	DropMemberNeeds(ctx context.Context, id int64) ([]TreeEdge, error)
	// ArchiveDissolved archives a dissolved tree.
	ArchiveDissolved(ctx context.Context, id int64) error
	// Startable: the tree's ready members, by id.
	Startable(ctx context.Context, id int64) ([]int64, error)
	// Launchable: released members of trees run by Stage (of connection; 0 =
	// any), by id.
	Launchable(ctx context.Context, connection int64) ([]int64, error)
	// ClearReady clears ready_at where an agent-run tree member is no longer
	// released.
	ClearReady(ctx context.Context) error
	// SetReady sets ready_at on newly released agent-run tree members and returns
	// their ids.
	SetReady(ctx context.Context) ([]int64, error)
	// NeedsInfo reads the tasks with these ids (unknown ids are skipped).
	NeedsInfo(ctx context.Context, ids []int64) ([]NeedInfo, error)
	IsArchived(ctx context.Context, taskID int64) (bool, error)
	// SetMembership puts the task in tree (nil: none) and bumps updated_at.
	// A task leaving a tree takes the tree's run-by as its own (ADR 0023).
	SetMembership(ctx context.Context, taskID int64, tree *int64) error
	// InheritNeeds gives the task's dependents its needs and returns the
	// added edges, by task then need.
	InheritNeeds(ctx context.Context, taskID int64) ([]TreeEdge, error)
	// TouchDependents bumps the task's dependents' updated_at.
	TouchDependents(ctx context.Context, taskID int64) error
	// DropNeeds removes every need edge of the task, both ways, and returns
	// them, by task then need.
	DropNeeds(ctx context.Context, taskID int64) ([]TreeEdge, error)
	NeedsState(ctx context.Context, taskID int64) (NeedsState, error)
	// Needs are the task's needs, by id.
	Needs(ctx context.Context, taskID int64) ([]int64, error)
	// WouldCycle: need already (transitively) needs taskID.
	WouldCycle(ctx context.Context, taskID, need int64) (bool, error)
	// KeepNeeds drops the task's needs not in keep and returns them, by
	// need.
	KeepNeeds(ctx context.Context, taskID int64, keep []int64) ([]TreeEdge, error)
	AddNeed(ctx context.Context, taskID, need int64) error
}
