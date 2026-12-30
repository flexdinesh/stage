package contract

import "time"

// JournalOwner selects exactly one task or tree.
type JournalOwner struct {
	TaskID *int64
	TreeID *int64
}

type JournalEntry struct {
	Attribution
	SourceSession *SessionRef `json:"sourceSession"`
	ID            int64       `json:"id"`
	Kind          string      `json:"kind"`
	TaskID        *int64      `json:"taskId"`
	TreeID        *int64      `json:"treeId"`
	SourceTaskID  *int64      `json:"sourceTaskId"`
	Attempt       *int        `json:"attempt"`
	Category      string      `json:"category"`
	Text          string      `json:"text"`
	EventType     string      `json:"eventType"`
	FromTreeID    *int64      `json:"fromTreeId"`
	ToTreeID      *int64      `json:"toTreeId"`
	CreatedAt     time.Time   `json:"createdAt"`
	// CreatedBy: the user who wrote the note or caused the Go-written event;
	// derived events (docs/storage.md "Journal events") carry the default
	// user.
	CreatedBy int64 `json:"createdBy"`
	// SourceMachineID: the machine whose agent gateway forwarded the write
	// (nil: not through a gateway).
	SourceMachineID *int64 `json:"sourceMachineId"`
	Truncated       bool   `json:"truncated"`
}

// JournalQuery contains only the filters a client can send. The server supplies the viewer.
type JournalQuery struct {
	// Q is the Search capability (docs/storage.md "Search"): a
	// case-insensitive substring of the entry text, every character
	// literal; it filters without changing the order or paging.
	Kind, Category, Q, Cursor string
	TaskID                    *int64
	Limit                     int
}

type JournalPage struct {
	Entries    []JournalEntry `json:"entries"`
	NextCursor *string        `json:"nextCursor"`
}

type AppendNoteInput struct {
	SourceSession *SessionRef `json:"sourceSession,omitempty"`
	Text          string      `json:"text"`
	Category      string      `json:"category"`
	RequestID     string      `json:"requestId"`
	SourceTaskID  *int64      `json:"sourceTaskId"`
}
