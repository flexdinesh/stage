package contract

import "time"

// Goal is something a person wants done, ticked by hand (ADR 0037). It has no
// harness, session or execution state; ProjectID nil = no project.
type Goal struct {
	ID int64 `json:"id"`
	// StageLink opens the goal in Stage; omitted in lists.
	StageLink    string  `json:"stageLink,omitempty"`
	Title        string  `json:"title"`
	Note         string  `json:"note"`
	ProjectID    *int64  `json:"projectId"`
	ProjectTitle *string `json:"projectTitle"`
	// DoneAt: when it was ticked (nil while open), DoneBy who did.
	DoneAt *time.Time `json:"doneAt"`
	DoneBy *By        `json:"doneBy"`
	// Items in the order they were added.
	Items     []GoalItem `json:"items"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	CreatedBy int64      `json:"createdBy"`
	// Attribution is who added it.
	Attribution
	WorkScopeFields
}

// GoalItem is one line of a goal's checklist.
type GoalItem struct {
	ID     int64      `json:"id"`
	Title  string     `json:"title"`
	DoneAt *time.Time `json:"doneAt"`
	DoneBy *By        `json:"doneBy"`
}

// GoalStatus filters goals: open, done or all.
type GoalStatus string

const (
	GoalsOpen GoalStatus = "open"
	GoalsDone GoalStatus = "done"
	GoalsAll  GoalStatus = "all"
)

// GoalStatuses are the filter's values.
var GoalStatuses = []string{string(GoalsOpen), string(GoalsDone), string(GoalsAll)}
