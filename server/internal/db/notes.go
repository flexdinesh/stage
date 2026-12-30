package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/notes"
)

// Notes (ADR 0043): markdown that people and agents keep. Nothing here
// launches, observes or completes anything, and an open checklist item never
// holds a task back.

type (
	Note        = store.Note
	NoteSummary = store.NoteSummary
	NoteStatus  = store.NoteStatus
	NoteFilter  = store.NoteFilter
	NoteEdit    = contract.NoteEdit
)

const (
	NotesOpen     = store.NotesOpen
	NotesArchived = store.NotesArchived
	NotesAll      = store.NotesAll
)

const (
	maxNoteTitle = 500       // characters
	maxNoteBody  = 64 * 1024 // UTF-8 bytes
)

// CodeNoteChanged: the write names a revision that is no longer the note's.
const CodeNoteChanged = "note_changed"

// NewNote is a note to create. Without a project it takes its task's.
type NewNote struct {
	Title      string
	Body       string
	ProjectID  *int64
	TaskID     *int64
	Pinned     bool
	Visibility Visibility
}

// NotePatch changes a note's Set fields. Edits and Append change passages of
// the text as it is now; Body replaces all of it and needs Revision, the one
// it was read at.
type NotePatch struct {
	Title     Optional[string] `json:"title"`
	Body      Optional[string] `json:"body"`
	Edits     []NoteEdit       `json:"edits"`
	Append    string           `json:"append"`
	ProjectID Optional[int64]  `json:"projectId"`
	TaskID    Optional[int64]  `json:"taskId"`
	Pinned    Optional[bool]   `json:"pinned"`
	Archived  Optional[bool]   `json:"archived"`
	Revision  *int64           `json:"revision"`
}

// NoteTick ticks (Done) or unticks numbered checklist items.
type NoteTick struct {
	Items    []int  `json:"items"`
	Done     bool   `json:"done"`
	Revision *int64 `json:"revision"`
}

func noteTitle(v string) (string, error) {
	v = strings.Join(strings.Fields(v), " ")
	if v == "" {
		return "", Invalid("title must be a non-empty string")
	}
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > maxNoteTitle {
		return "", Invalid("title must be UTF-8, at most %d characters", maxNoteTitle)
	}
	return v, nil
}

func noteBody(v string) (string, error) {
	v = strings.TrimRight(strings.ReplaceAll(v, "\r\n", "\n"), " \t\n")
	if !utf8.ValidString(v) || len(v) > maxNoteBody {
		return "", Invalid("body must be UTF-8, at most 64 KiB")
	}
	return v, nil
}

// noteProject is id's canonical project in the viewer's team.
func noteProject(ctx context.Context, tx store.Tx, id int64) (int64, error) {
	p, err := projectID(ctx, tx, id)
	if errors.Is(err, ErrNotFound) {
		return 0, Invalid("unknown projectId")
	}
	return p, err
}

// noteTask is the task id the viewer sees.
func noteTask(ctx context.Context, tx store.Tx, id int64) (Task, error) {
	err := guardWork(ctx, tx, WorkTask, id)
	if err == nil {
		var t Task
		if t, err = tx.Tasks().Get(ctx, id); err == nil {
			return t, nil
		}
	}
	if errors.Is(err, ErrNotFound) {
		return Task{}, Invalid("unknown taskId")
	}
	return Task{}, err
}

// withItems reads n's checklist from its text.
func withItems(n Note) Note {
	items := notes.Items(n.Body)
	n.Items = make([]contract.NoteItem, 0, len(items))
	for _, it := range items {
		n.Items = append(n.Items, contract.NoteItem(it))
	}
	n.Unticked = notes.Unticked(items)
	return n
}

// lockNote locks note id the viewer sees and refuses a write that names
// another revision.
func lockNote(ctx context.Context, tx store.Tx, id int64, revision *int64) (Note, error) {
	if err := guardWork(ctx, tx, WorkNote, id); err != nil {
		return Note{}, err
	}
	if err := tx.Notes().Lock(ctx, id); err != nil {
		return Note{}, err
	}
	n, err := getNote(ctx, tx, id)
	if err == nil && revision != nil && *revision != n.Revision {
		by := "a person"
		if n.UpdatedBy == ByAgent {
			by = "an agent"
		}
		err = &ConflictError{Code: CodeNoteChanged, Msg: fmt.Sprintf("Note %d changed since revision %d: %s saved revision %d. Read it again, then make your change.", id, *revision, by, n.Revision)}
	}
	return n, err
}

func getNote(ctx context.Context, tx store.Tx, id int64) (Note, error) {
	n, err := tx.Notes().Get(ctx, id, viewerFilter(ctx))
	if errors.Is(err, ErrNotFound) {
		return Note{}, workNotFound(WorkNote, id)
	}
	return withItems(n), err
}

// ListNotes lists the notes the viewer sees, without their text: pinned
// first, then the last changed first.
func (s *Store) ListNotes(ctx context.Context, f NoteFilter) ([]NoteSummary, error) {
	f.Viewer = viewerFilter(ctx)
	f.Query = strings.TrimSpace(f.Query)
	found, err := read(ctx, s, func(tx store.Tx) ([]Note, error) {
		if v, ok := WorkViewerFrom(ctx); ok {
			if _, err := currentScope(ctx, tx, v); err != nil {
				return nil, err
			}
		}
		return tx.Notes().List(ctx, f)
	})
	if err != nil {
		return nil, err
	}
	out := make([]NoteSummary, 0, len(found))
	for _, n := range found {
		if n = withItems(n); !f.Unticked || n.Unticked > 0 {
			out = append(out, n.NoteSummary)
		}
	}
	return out, nil
}

func (s *Store) GetNote(ctx context.Context, id int64) (Note, error) {
	return read(ctx, s, func(tx store.Tx) (Note, error) {
		if err := guardWork(ctx, tx, WorkNote, id); err != nil {
			return Note{}, err
		}
		return getNote(ctx, tx, id)
	})
}

func (s *Store) CreateNote(ctx context.Context, in NewNote) (Note, error) {
	title, err := noteTitle(in.Title)
	if err != nil {
		return Note{}, err
	}
	body, err := noteBody(in.Body)
	if err != nil {
		return Note{}, err
	}
	visibility, owner, err := creationScope(ctx, in.Visibility)
	if err != nil {
		return Note{}, err
	}
	return write(ctx, s, func(tx store.Tx) (Note, error) {
		row := store.NoteInsert{Visibility: visibility, OwnerUserID: owner, Title: title, Body: body, Pinned: in.Pinned,
			By: actingBy(ctx), CreatedBy: ActingUser(ctx), Attribution: WorkAttribution(ctx)}
		if v, ok := WorkViewerFrom(ctx); ok {
			if _, err := currentScope(ctx, tx, v); err != nil {
				return Note{}, err
			}
			row.TeamID = &v.TeamID
		}
		project := in.ProjectID
		if in.TaskID != nil {
			t, err := noteTask(ctx, tx, *in.TaskID)
			if err != nil {
				return Note{}, err
			}
			row.TaskID = &t.ID
			if project == nil {
				project = &t.ProjectID
			}
		}
		if project != nil {
			p, err := noteProject(ctx, tx, *project)
			if err != nil {
				return Note{}, err
			}
			row.ProjectID = &p
		}
		id, err := tx.Notes().Insert(ctx, row)
		if err != nil {
			return Note{}, err
		}
		return getNote(ctx, tx, id)
	})
}

// noteText is n's text after p's body, or its edits and then its append.
func noteText(n Note, p NotePatch) (string, error) {
	body := n.Body
	if p.Body.Set {
		body = p.Body.V
	}
	for i, e := range p.Edits {
		// The text is stored with \n line ends.
		next, err := notes.Replace(body, strings.ReplaceAll(e.Old, "\r\n", "\n"), e.New)
		if err != nil {
			return "", Invalid("edits[%d]: %s. Nothing was changed.", i, err)
		}
		body = next
	}
	if p.Append != "" {
		body = notes.Append(body, strings.ReplaceAll(p.Append, "\r\n", "\n"))
	}
	return noteBody(body)
}

// UpdateNote changes note id. Pinning, archiving and a patch that changes
// nothing count no revision.
func (s *Store) UpdateNote(ctx context.Context, id int64, p NotePatch) (Note, error) {
	if p.Body.Set && p.Revision == nil {
		return Note{}, Invalid("body replaces the whole text: name the revision you read, or change part of it with edits or append")
	}
	if p.Body.Set && (len(p.Edits) > 0 || p.Append != "") {
		return Note{}, Invalid("choose body, or edits and append")
	}
	if p.Body.Null || p.Pinned.Null || p.Archived.Null {
		return Note{}, Invalid("body, pinned and archived cannot be null")
	}
	u := store.NoteUpdate{Title: p.Title, Pinned: p.Pinned, Archived: p.Archived, By: actingBy(ctx)}
	if u.Title.Set {
		var err error
		if u.Title.V, err = noteTitle(u.Title.V); err != nil {
			return Note{}, err
		}
	}
	return write(ctx, s, func(tx store.Tx) (Note, error) {
		n, err := lockNote(ctx, tx, id, p.Revision)
		if err != nil {
			return Note{}, err
		}
		u := u
		u.Title.Set = u.Title.Set && u.Title.V != n.Title
		if p.Body.Set || len(p.Edits) > 0 || p.Append != "" {
			body, err := noteText(n, p)
			if err != nil {
				return Note{}, err
			}
			u.Body = Optional[string]{Set: body != n.Body, V: body}
		}
		if p.ProjectID.Set && !p.ProjectID.Null {
			if p.ProjectID.V, err = noteProject(ctx, tx, p.ProjectID.V); err != nil {
				return Note{}, err
			}
		}
		if p.ProjectID.Set && !sameID(p.ProjectID.Ptr(), n.ProjectID) {
			u.ProjectID = p.ProjectID
		}
		if p.TaskID.Set && !sameID(p.TaskID.Ptr(), n.TaskID) {
			if !p.TaskID.Null {
				if _, err := noteTask(ctx, tx, p.TaskID.V); err != nil {
					return Note{}, err
				}
			}
			u.TaskID = p.TaskID
		}
		if err := tx.Notes().Update(ctx, id, u); err != nil {
			return Note{}, err
		}
		return getNote(ctx, tx, id)
	})
}

func sameID(a, b *int64) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// TickNote ticks or unticks checklist items of note id; ticking a ticked one
// changes nothing.
func (s *Store) TickNote(ctx context.Context, id int64, in NoteTick) (Note, error) {
	if len(in.Items) == 0 {
		return Note{}, Invalid("items: name at least one checklist item by its number")
	}
	return write(ctx, s, func(tx store.Tx) (Note, error) {
		n, err := lockNote(ctx, tx, id, in.Revision)
		if err != nil {
			return Note{}, err
		}
		body, err := notes.Tick(n.Body, in.Items, in.Done)
		if err != nil {
			return Note{}, Invalid("%s", err)
		}
		if body == n.Body {
			return n, nil
		}
		if err := tx.Notes().Update(ctx, id, store.NoteUpdate{Body: Optional[string]{Set: true, V: body}, By: actingBy(ctx)}); err != nil {
			return Note{}, err
		}
		return getNote(ctx, tx, id)
	})
}

// DeleteNote deletes note id for good.
func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if _, err := lockNote(ctx, tx, id, nil); err != nil {
			return err
		}
		return tx.Notes().Delete(ctx, id)
	})
}
