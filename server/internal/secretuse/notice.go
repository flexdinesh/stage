package secretuse

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// A navigation hint only. No proposal, reference, revision or decision enters
// the task projection, inbox, push queue or browser history.
type reviewHint struct {
	id      string
	attempt int
	expires time.Time
}

func (s *Service) announce(ctx context.Context, e *hostEntry) {
	e.reviewID = uuid.NewString()
	s.mu.Lock()
	s.pending[e.run.TaskID] = reviewHint{e.reviewID, e.run.Attempt, e.row.Expires}
	s.mu.Unlock()
	if s.Notify != nil {
		s.Notify(ctx, e.run.TaskID, e.run.Attempt, e.reviewID)
	}
}

func (s *Service) dismiss(e *hostEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[e.run.TaskID].id == e.reviewID {
		delete(s.pending, e.run.TaskID)
	}
}

// ReviewID returns the current public link marker. Zero attempt matches
// any attempt for comparison with an already issued notification.
func (s *Service) ReviewID(task int64, attempt int) string {
	if s == nil || s.provider == nil && s.worker == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.pending[task]
	if (attempt == 0 || attempt == h.attempt) && time.Now().Before(h.expires) {
		return h.id
	}
	return ""
}
