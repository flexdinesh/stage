package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	Note        = contract.Note
	NoteSummary = contract.NoteSummary
	NoteStatus  = contract.NoteStatus
)

const (
	NotesOpen     = contract.NotesOpen
	NotesArchived = contract.NotesArchived
	NotesAll      = contract.NotesAll
)

// NoteFilter selects notes; Viewer nil is unrestricted.
type NoteFilter struct {
	Status    NoteStatus // "" = open
	ProjectID *int64
	TaskID    *int64
	// Query is literal text in the title or the text, any case.
	Query string
	// Unticked keeps notes with an open checklist item (applied over the
	// repository's rows: items are read from the text).
	Unticked bool
	Viewer   *WorkViewer
}

// NoteInsert is a new note's row; TeamID nil is the default team.
type NoteInsert struct {
	TeamID      *int64
	Visibility  Visibility
	OwnerUserID *int64
	ProjectID   *int64
	TaskID      *int64
	Title       string
	Body        string
	Pinned      bool
	By          By
	CreatedBy   int64
	Attribution Attribution
}

// NoteUpdate sets a note's Set fields. Editing the title, text, project or
// task also counts a revision, by By.
type NoteUpdate struct {
	Title     Optional[string]
	Body      Optional[string]
	ProjectID Optional[int64]
	TaskID    Optional[int64]
	Pinned    Optional[bool]
	Archived  Optional[bool]
	By        By
}

// Edits reports whether u changes what a revision counts.
func (u NoteUpdate) Edits() bool {
	return u.Title.Set || u.Body.Set || u.ProjectID.Set || u.TaskID.Set
}

// Notes is the notes repository (ADR 0043). It holds no rules, and leaves
// Items and Unticked empty: the use cases read them from the text.
type Notes interface {
	// Lock serializes read-check-write use cases on one note (a no-op on
	// SQLite); a missing note is skipped.
	Lock(ctx context.Context, id int64) error
	// List orders pinned notes first, then the last changed first. A task the
	// viewer may not see reads as none, here and in Get.
	List(ctx context.Context, f NoteFilter) ([]Note, error)
	Get(ctx context.Context, id int64, viewer *WorkViewer) (Note, error)
	Insert(ctx context.Context, in NoteInsert) (int64, error)
	Update(ctx context.Context, id int64, u NoteUpdate) error
	Delete(ctx context.Context, id int64) error
}
