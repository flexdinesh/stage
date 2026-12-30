package contract

import "time"

// NoteSummary is a note without its text, as lists carry it (ADR 0043):
// markdown that people and agents keep, with an optional project and task.
// It is never work to run.
type NoteSummary struct {
	ID int64 `json:"id"`
	// StageLink opens the note in Stage; omitted in lists.
	StageLink    string  `json:"stageLink,omitempty"`
	Title        string  `json:"title"`
	ProjectID    *int64  `json:"projectId"`
	ProjectTitle *string `json:"projectTitle"`
	// TaskID is the task the note belongs to; nil for none, or for one the
	// caller may not see.
	TaskID    *int64  `json:"taskId"`
	TaskTitle *string `json:"taskTitle"`
	Pinned    bool    `json:"pinned"`
	// ArchivedAt: put away, out of the default list; nil while open.
	ArchivedAt *time.Time `json:"archivedAt"`
	// Items are the checklist lines of the text, in reading order; Unticked
	// counts the open ones.
	Items    []NoteItem `json:"items"`
	Unticked int        `json:"unticked"`
	// Revision counts changes to the title, text, project and task. A write
	// that names an older one is refused (409 note_changed).
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is the last such change, UpdatedBy who made it.
	UpdatedAt time.Time `json:"updatedAt"`
	UpdatedBy By        `json:"updatedBy"`
	CreatedBy int64     `json:"createdBy"`
	// Attribution is who added it.
	Attribution
	WorkScopeFields
}

// Note is a note with its markdown text.
type Note struct {
	NoteSummary
	Body string `json:"body"`
}

// NoteItem is a checklist line ("- [ ] text"), numbered from 1; Line is its
// 1-based line in the text.
type NoteItem struct {
	N    int    `json:"n"`
	Line int    `json:"line"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// NoteEdit replaces the one passage of a note's text that reads Old.
type NoteEdit struct {
	Old string `json:"old" jsonschema:"the exact text to replace; it must be in the note once"`
	New string `json:"new" jsonschema:"the text to put in its place; empty removes it"`
}

// NoteStatus filters notes: open, archived or all.
type NoteStatus string

const (
	NotesOpen     NoteStatus = "open"
	NotesArchived NoteStatus = "archived"
	NotesAll      NoteStatus = "all"
)

// NoteStatuses are the filter's values.
var NoteStatuses = []string{string(NotesOpen), string(NotesArchived), string(NotesAll)}
