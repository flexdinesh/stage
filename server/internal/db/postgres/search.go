//go:build postgres

package postgres

import (
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Search (docs/storage.md "Search"): TaskFilter.Q and JournalQuery.Q match
// as case-insensitive substrings with LIKE metacharacters literal, by ILIKE.
// The pg_trgm GIN indexes from migration 0029 serve queries of 3 or more
// characters; the planner scans for shorter ones. Case folding follows the
// database's LC_CTYPE.

// searchTasks matches q against the task title, prompt, branch or pull
// requests.
func searchTasks(w *where, q string) string {
	p := w.arg(likePattern(q))
	return "(" + likeSQL("t.title", p) + " OR " + likeSQL("t.prompt", p) + " OR " + searchWork(w, q, p) + ")"
}

// searchWork matches q against the task's recorded branch and pull requests
// (store.PullRequestSearch); p is q's likePattern placeholder. The ids are an
// array, not IN (SELECT): only an indexable condition lets the OR with the
// title and prompt keep their trigram indexes.
func searchWork(w *where, q, p string) string {
	match := likeSQL("d.branch", p)
	suffix, part := store.PullRequestSearch(q)
	if pattern := pullRequestPattern(suffix, part); pattern != "" {
		match += " OR EXISTS (SELECT 1 FROM jsonb_array_elements(d.pull_requests) pr WHERE " + likeSQL("pr->>'url'", w.arg(pattern)) + ")"
	}
	return "t.id = ANY (ARRAY(SELECT d.task_id FROM task_work_details d WHERE " + match + "))"
}

// searchJournal matches q against the journal entry text.
func searchJournal(w *where, q string) string {
	return likeSQL("text", w.arg(likePattern(q)))
}

// pullRequestPattern is the LIKE pattern for a pull request URL ending in
// suffix or containing part ("" for neither).
func pullRequestPattern(suffix, part string) string {
	switch {
	case suffix != "":
		return "%" + suffix
	case part != "":
		return likePattern(part)
	}
	return ""
}

// likePattern escapes LIKE metacharacters (escape character \) for a
// substring match; use the placeholder with likeSQL.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// likeSQL matches col against a likePattern placeholder case-insensitively.
func likeSQL(col, pattern string) string {
	return col + " ILIKE " + pattern + `::text ESCAPE '\'`
}
