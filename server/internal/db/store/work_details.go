package store

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	WorkDetails      = contract.WorkDetails
	WorkDetailsInput = contract.WorkDetailsInput
	PullRequest      = contract.PullRequest
)

// WorkDetailsRows is the work details repository (task_work_details, ADR
// 0039): one row per task.
type WorkDetailsRows interface {
	// For is the details of each of ids that has a row.
	For(ctx context.Context, ids []int64) (map[int64]WorkDetails, error)
	// Put writes task id's row; the repository sets updated_at.
	Put(ctx context.Context, id int64, d WorkDetails) error
}

// PullRequestSearch is what a task search q matches a pull request URL by: a
// number (503, #503) its last path segment, text with a slash (a pasted URL,
// owner/repo) any part. Other text names no pull request: a repository's name
// would match every task that has one.
func PullRequestSearch(q string) (suffix, part string) {
	q = strings.TrimRight(strings.TrimSpace(q), "/")
	n := strings.TrimPrefix(q, "#")
	if n != "" && strings.Trim(n, "0123456789") == "" {
		return "/" + n, ""
	}
	if strings.Contains(q, "/") {
		return "", q
	}
	return "", ""
}
