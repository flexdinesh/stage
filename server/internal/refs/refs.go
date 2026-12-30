// Package refs parses references to stage tasks, trees, schedules, notes, projects,
// journal entries and sessions: the links the web UI copies (and their
// markdown form), the desktop's deep links (stage://tasks/12, one scheme per
// installation identity), "#12" and bare ids. A journal entry is its owner's
// task or tree link with ?entry=<id>. A harness's own session links are not
// parsed here: the connection's adapter resolves them
// (execution.LinkResolver). Agents pass whatever the user pasted; the host of
// a stage link is ignored because the same stage is reached at many addresses (loopback,
// tailnet, phone).
//
// A link may carry its team (Teams v1, docs/api.md "References"): /t/<team
// id>/ directly before the kind (web, Markdown and stage://t/<team id>/...
// deep links). Parse reports it as TeamID; a malformed qualifier is
// ErrQualifier, which no resolver may reinterpret. A deep link may also name
// its server by installation id (?server=<id>), reported as Server.
package refs

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a reference names.
type Kind string

const (
	KindTask     Kind = "task"
	KindTree     Kind = "tree"
	KindSession  Kind = "session"
	KindSchedule Kind = "schedule"
	KindNote     Kind = "note"
	KindProject  Kind = "project"
	KindJournal  Kind = "journal"
)

// Ref is a parsed reference: TaskID for a task, TreeID for a tree,
// ScheduleID for a schedule, NoteID for a note, ProjectID for a project, EntryID and its owner's
// TaskID or TreeID for a journal entry, SessionID (the external session id;
// ConnectionID 0 when the reference names none) for a session.
type Ref struct {
	// Server is the installation id a deep link names (?server=), "" when it
	// names none: the record is on that server only.
	Server string
	// TeamID is the link's team qualifier (0: none, the bound team).
	TeamID       int64
	ConnectionID int64
	Kind         Kind
	TaskID       int64
	TreeID       int64
	ScheduleID   int64
	NoteID       int64
	ProjectID    int64
	EntryID      int64
	SessionID    string
}

// ErrInvalid: the input names no task, tree, schedule, note, project, journal entry
// or session.
var ErrInvalid = errors.New("not a stage task, tree, schedule, note, project, journal entry or session reference: want a stage link (/tasks/<id>, /trees/<id>, /schedules/<id>, /notes/<id>, /projects/<id>, /tasks/<id>?entry=<id>, /sessions/<id>, stage://tasks/<id>), a harness session link, #<task id> or a session id")

// ErrQualifier: a stage link's team qualifier is malformed. It is final:
// callers never fall back to another reading of the input.
var ErrQualifier = errors.New("malformed team in a stage link: want /t/<team id>/ before the task, tree, schedule, note, project or session")

// mdLink matches a whole markdown link, as "Copy link" produces.
var mdLink = regexp.MustCompile(`^\[.*\]\((\S+)\)$`)

var taskNum = regexp.MustCompile(`^#?([1-9][0-9]{0,17})$`)

// deepLink matches the desktop's deep-link schemes: "stage" and the
// developer identities' "stage-<suffix>" (docs/desktop.md).
var deepLink = regexp.MustCompile(`(?i)^stage(-[a-z0-9-]+)?://`)

// Parse reads one reference.
func Parse(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	if m := mdLink.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "<"), ">")
	if s == "" {
		return Ref{}, ErrInvalid
	}
	if m := taskNum.FindStringSubmatch(s); m != nil {
		return taskRef(m[1])
	}
	lower := strings.ToLower(s)
	switch {
	case deepLink.MatchString(s):
		return parseDeepLink(s)
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return parseWebLink(s)
	case strings.HasPrefix(s, "/"):
		u, err := url.Parse(s)
		if err != nil {
			return Ref{}, ErrInvalid
		}
		return stagePath(u)
	}
	if strings.HasPrefix(s, "#") || strings.ContainsAny(s, " \t\r\n/") {
		return Ref{}, ErrInvalid
	}
	return Ref{Kind: KindSession, SessionID: s}, nil
}

func taskRef(digits string) (Ref, error) {
	id, err := positiveID(digits)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Kind: KindTask, TaskID: id}, nil
}

func treeRef(digits string) (Ref, error) {
	id, err := positiveID(digits)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Kind: KindTree, TreeID: id}, nil
}

func scheduleRef(digits string) (Ref, error) {
	id, err := positiveID(digits)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Kind: KindSchedule, ScheduleID: id}, nil
}

// noteRef reads a note's id; notes were goals (ADR 0043), so an old
// /goals/<id> link is the note with that id.
func noteRef(digits string) (Ref, error) {
	id, err := positiveID(digits)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Kind: KindNote, NoteID: id}, nil
}

func projectRef(digits string) (Ref, error) {
	id, err := positiveID(digits)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Kind: KindProject, ProjectID: id}, nil
}

// ownerRef reads a task ("tasks") or tree ("trees") id, or a journal entry
// of it when u names one (?entry=<id>).
func ownerRef(kind, digits string, u *url.URL) (Ref, error) {
	r, err := taskRef(digits)
	if kind == "trees" {
		r, err = treeRef(digits)
	}
	q := u.Query()
	if err != nil || !q.Has("entry") {
		return r, err
	}
	id, err := positiveID(q.Get("entry"))
	if err != nil {
		return Ref{}, err
	}
	r.Kind, r.EntryID = KindJournal, id
	return r, nil
}

// positiveID reads an id above zero.
func positiveID(digits string) (int64, error) {
	id, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrInvalid
	}
	return id, nil
}

// segments splits u's path into unescaped, non-empty segments.
func segments(u *url.URL) ([]string, bool) {
	var out []string
	for _, p := range strings.Split(u.EscapedPath(), "/") {
		if p == "" {
			continue
		}
		seg, err := url.PathUnescape(p)
		if err != nil {
			return nil, false
		}
		out = append(out, seg)
	}
	return out, true
}

// qualifier reads a team qualifier ("t", "<id>") ending at segs[k-1], the
// segment before the kind at segs[k]. ok false: none there.
func qualifier(segs []string, k int) (team int64, ok bool, err error) {
	if k < 2 || segs[k-2] != "t" {
		return 0, false, nil
	}
	id, err := positiveID(segs[k-1])
	if err != nil {
		return 0, true, ErrQualifier
	}
	return id, true, nil
}

// stagePath matches a stage page path ending in tasks/<id>, trees/<id>,
// schedules/<id>, notes/<id>, projects/<id> or sessions/<id>, optionally qualified by
// t/<team id>/ before the kind; any other prefix (a proxy sub-path), query
// (except a task or tree's entry) and fragment are ignored. Schedule, note and
// project paths must be the whole path (after a qualifier), so common
// foreign links (github.com/orgs/x/projects/3) are not read as stage links.
func stagePath(u *url.URL) (Ref, error) {
	segs, ok := segments(u)
	if !ok || len(segs) < 2 {
		return Ref{}, ErrInvalid
	}
	k := len(segs) - 2
	kind, id := segs[k], segs[k+1]
	var connection int64
	if kind == "sessions" && len(segs) >= 4 && segs[k-2] == "connections" {
		c, err := strconv.ParseInt(segs[k-1], 10, 64)
		if err != nil || c <= 0 {
			return Ref{}, ErrInvalid
		}
		connection, k = c, k-2
	}
	team, qualified, err := qualifier(segs, k)
	if err != nil {
		return Ref{}, err
	}
	whole := k == 0 || qualified && k == 2
	var r Ref
	switch kind {
	case "tasks", "trees":
		r, err = ownerRef(kind, id, u)
	case "schedules", "notes", "goals", "projects":
		if !whole {
			return Ref{}, ErrInvalid
		}
		switch kind {
		case "schedules":
			r, err = scheduleRef(id)
		case "notes", "goals":
			r, err = noteRef(id)
		default:
			r, err = projectRef(id)
		}
	case "sessions":
		r = Ref{Kind: KindSession, ConnectionID: connection, SessionID: id}
	default:
		return Ref{}, ErrInvalid
	}
	if err != nil {
		return Ref{}, err
	}
	r.TeamID = team
	return r, nil
}

// parseDeepLink reads stage://tasks/<id>, stage://trees/<id>,
// stage://schedules/<id>, stage://notes/<id>, stage://projects/<id> and stage://sessions/<id>
// (the host is the kind), or the same paths under stage://localhost/.
func parseDeepLink(s string) (Ref, error) {
	u, err := url.Parse(s)
	if err != nil {
		return Ref{}, ErrInvalid
	}
	segs, ok := segments(u)
	if !ok {
		return Ref{}, ErrInvalid
	}
	if host := strings.ToLower(u.Host); host != "" && host != "localhost" {
		segs = append([]string{host}, segs...)
	}
	var team int64
	if len(segs) > 0 && segs[0] == "t" {
		if len(segs) < 2 {
			return Ref{}, ErrQualifier
		}
		if team, err = positiveID(segs[1]); err != nil {
			return Ref{}, ErrQualifier
		}
		segs = segs[2:]
	}
	r, err := deepRef(segs, u)
	if err != nil {
		return Ref{}, err
	}
	r.TeamID, r.Server = team, u.Query().Get("server")
	return r, nil
}

// deepRef reads a deep link's unqualified segments.
func deepRef(segs []string, u *url.URL) (Ref, error) {
	if len(segs) == 4 && segs[0] == "connections" && segs[2] == "sessions" {
		connection, err := strconv.ParseInt(segs[1], 10, 64)
		if err != nil || connection <= 0 {
			return Ref{}, ErrInvalid
		}
		return Ref{Kind: KindSession, ConnectionID: connection, SessionID: segs[3]}, nil
	}
	if len(segs) != 2 {
		return Ref{}, ErrInvalid
	}
	switch segs[0] {
	case "tasks", "trees":
		return ownerRef(segs[0], segs[1], u)
	case "schedules":
		return scheduleRef(segs[1])
	case "notes", "goals":
		return noteRef(segs[1])
	case "projects":
		return projectRef(segs[1])
	case "sessions":
		return Ref{Kind: KindSession, SessionID: segs[1]}, nil
	}
	return Ref{}, ErrInvalid
}

// parseWebLink reads a stage page link (any host).
func parseWebLink(s string) (Ref, error) {
	u, err := url.Parse(s)
	if err != nil {
		return Ref{}, ErrInvalid
	}
	return stagePath(u)
}
