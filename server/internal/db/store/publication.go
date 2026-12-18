package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Publication sources (task_publications.source).
const (
	PublicationReport      = "report"
	PublicationObservation = "observation"
)

type Publication = contract.Publication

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
