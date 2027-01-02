package alerts

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/desktop/app/nav"
)

// Item is one inbox row from the stream (`notification` event).
type Item struct {
	ID int64
	// Event: needs_input, failed, ready, completed, agent_message, tree_completed,
	// schedule_started, schedule_skipped, done or update_blocked.
	Event     string
	CreatedAt time.Time
	Read      bool
	// Tag is the group (task-<n>, tree-<n>, schedule-<n>, machine-<n>, session-<id>;
	// task-<n>-message for an agent's messages), ""
	// for identity-less rows.
	Tag   string
	Title string
	Body  string
	// URL is the app path the server suggests (validated by Target).
	URL string
	// Tier is how loudly to alert: loud, normal or quiet (docs/api.md
	// "Push payload"); "" from an older server alerts like normal.
	Tier string
	// ProjectID is the one project the row is about, 0 for several, none or
	// an older server.
	ProjectID int64
}

// TierQuiet is the tier shown without sound.
const TierQuiet = "quiet"

// Note tags with a fixed meaning. OS notification IDs are
// "<server id>/<tag>" (local/task-7, local/summary), except TestID.
const (
	// SummaryID is the tag of a server's "N more in Stage" catch-up
	// summary; it opens the inbox.
	SummaryID = "summary"
	// TestID is the confirmation and test notification; it opens Settings.
	TestID = "test"
)

// noteID is the notification tag of an item: its group tag (a newer row
// of the group replaces the shown one), notification-<id> without a tag.
func noteID(it Item) string {
	if it.Tag != "" {
		return it.Tag
	}
	return "notification-" + strconv.FormatInt(it.ID, 10)
}

// PlanCatchUp picks the catch-up notifications after a reconnect: unread
// rows created within window before now and with a group tag, the newest
// per tag; the max newest groups are shown, oldest first, the rest are
// summarized (oldest first).
func PlanCatchUp(items []Item, now time.Time, window time.Duration, max int) (show, summarized []Item) {
	newest := map[string]Item{}
	for _, it := range items {
		if it.Read || it.Tag == "" || it.CreatedAt.IsZero() || now.Sub(it.CreatedAt) > window {
			continue
		}
		if cur, ok := newest[it.Tag]; !ok || it.ID > cur.ID {
			newest[it.Tag] = it
		}
	}
	groups := make([]Item, 0, len(newest))
	for _, it := range newest {
		groups = append(groups, it)
	}
	// Newest first.
	slices.SortFunc(groups, func(a, b Item) int { return cmp.Compare(b.ID, a.ID) })
	if max < 0 {
		max = 0
	}
	if len(groups) > max {
		show, summarized = groups[:max], groups[max:]
	} else {
		show = groups
	}
	slices.Reverse(show)
	slices.Reverse(summarized)
	return show, summarized
}

// Target is the app path a click on notification id opens: its known URL
// (from the shown notification) when nav.AlertPath allows it, else the
// path derived from the ID (task-N → /tasks/N, session-X → /?inbox,
// summary → /?inbox, test → /settings), else /.
func Target(id string, known map[string]string) string {
	if u, ok := known[id]; ok {
		if p, ok := nav.AlertPath(u); ok {
			return p
		}
	}
	var derived string
	switch {
	case id == SummaryID:
		derived = "/?inbox"
	case id == TestID:
		derived = "/settings"
	case strings.HasPrefix(id, "task-"):
		derived = "/tasks/" + strings.TrimSuffix(strings.TrimPrefix(id, "task-"), "-message")
	case strings.HasPrefix(id, "tree-"):
		derived = "/trees/" + strings.TrimPrefix(id, "tree-")
	case strings.HasPrefix(id, "schedule-"):
		derived = "/schedules/" + strings.TrimPrefix(id, "schedule-")
	case strings.HasPrefix(id, "machine-"):
		derived = "/machines/" + strings.TrimPrefix(id, "machine-") + "/settings"
	case strings.HasPrefix(id, "session-"):
		derived = "/?inbox"
	}
	if p, ok := nav.AlertPath(derived); ok {
		return p
	}
	return "/"
}

// isGroupTag reports whether id is a task-, tree-, schedule-, machine- or session-
// group (closed when its group has no unread rows).
func isGroupTag(id string) bool {
	for _, prefix := range []string{"task-", "tree-", "schedule-", "machine-", "session-"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// parseTime parses a stream createdAt (RFC 3339, with or without
// fraction; a space separator or no zone, read as UTC, are accepted).
// Unparseable is the zero time.
func parseTime(s string) time.Time {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999Z07",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05.999999999",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
