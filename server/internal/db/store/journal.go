package store

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	JournalOwner = contract.JournalOwner
	JournalEntry = contract.JournalEntry
)

type JournalQuery struct {
	// Q is the Search capability (docs/storage.md "Search"): a
	// case-insensitive substring of the entry text, every character
	// literal; it filters without changing the order or paging.
	Kind, Category, Q, Cursor string
	TaskID                    *int64
	Limit                     int
	// Viewer filters entries to what one work viewer may see (nil:
	// unrestricted): an entry of a task, or citing a source task, the
	// viewer cannot see is left out (a deleted task's entries stay).
	Viewer *WorkViewer `json:"-"`
}

type (
	JournalPage     = contract.JournalPage
	AppendNoteInput = contract.AppendNoteInput
)

// JournalEvent is an event row db derives from a change in the same Write
// (docs/storage.md "Journal events").
type JournalEvent struct {
	TaskID, TreeID, SourceTaskID *int64
	SourceSessionID              *int64
	Attempt                      *int
	EventType, Text              string
	FromTreeID, ToTreeID         *int64
	// At is the event time (nil: now).
	At          *time.Time
	Attribution Attribution
}

// Journal is the task and tree journal repository.
type Journal interface {
	// OwnerRevision is a tree's membership revision (0 for a task;
	// ErrNotFound for an unknown owner).
	OwnerRevision(ctx context.Context, o JournalOwner) (int64, error)
	Get(ctx context.Context, id int64) (JournalEntry, error)
	// NoteByRequest is o's note written with requestID (ErrNotFound).
	NoteByRequest(ctx context.Context, o JournalOwner, requestID string) (JournalEntry, error)
	InsertNote(ctx context.Context, o JournalOwner, in AppendNoteInput, sourceSessionID *int64, createdBy int64, sourceMachine *int64, attribution Attribution) (JournalEntry, error)
	// InsertEvent appends a derived event, retaining the legacy creator default.
	InsertEvent(ctx context.Context, e JournalEvent) error
	// Read pages o's entries matching q, newest first: at most limit
	// entries with id < before (0: from the newest).
	Read(ctx context.Context, o JournalOwner, q JournalQuery, before int64, limit int) ([]JournalEntry, error)
	// Duplicated records that task dst was duplicated from src.
	Duplicated(ctx context.Context, dst, src, createdBy int64, sourceMachine *int64, attribution Attribution) error
	// LaunchContext is the attempt's frozen instructions (ErrNotFound).
	LaunchContext(ctx context.Context, taskID int64, attempt int) (string, error)
	SetLaunchContext(ctx context.Context, taskID int64, attempt int, instructions string) error
}
