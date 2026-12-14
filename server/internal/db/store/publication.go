package store

import (
	"context"
	"time"
)

// Publication sources (task_publications.source).
const (
	PublicationReport      = "report"
	PublicationObservation = "observation"
)

// Publication is one structured result Stage published for a task (#901,
// docs/storage.md "Published results"): only shareable metadata, already
// sanitized by the publisher. Revision orders a task's publications;
// Version is the sanitizing rule set that produced it. Absent fields stay
// nil or empty.
type Publication struct {
	ID        int64        `json:"id"`
	TaskID    int64        `json:"taskId"`
	Attempt   *int         `json:"attempt"`
	Revision  int64        `json:"revision"`
	Version   int          `json:"version"`
	Source    string       `json:"source"`
	Summary   *string      `json:"summary"`
	Links     []ReportLink `json:"links"`
	PRURL     *string      `json:"prUrl"`
	Commit    *string      `json:"commit"`
	CreatedAt time.Time    `json:"createdAt"`
}

// NewPublication is a publication to insert; the repository assigns the
// task's next revision.
type NewPublication struct {
	TaskID  int64
	Attempt *int
	Version int
	Source  string
	Summary *string
	Links   []ReportLink
	PRURL   *string
	Commit  *string
}

// Publications is the published result repository.
type Publications interface {
	// Insert records p at the task's next revision (the caller holds the
	// task lock).
	Insert(ctx context.Context, p NewPublication) (Publication, error)
	// Latest is the task's newest publication (ErrNotFound: none).
	Latest(ctx context.Context, taskID int64) (Publication, error)
	// LatestFor is the newest publication of each of ids that has one.
	LatestFor(ctx context.Context, ids []int64) (map[int64]Publication, error)
	// Pin records publicationID on acceptance acceptanceID.
	Pin(ctx context.Context, acceptanceID, publicationID int64) error
}
