package api

import (
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// stopJSON is a run's stop request in a response (#900): its delivery
// state, the requested disposition and when it was requested and last
// changed.
type stopJSON struct {
	State       string     `json:"state"`
	Disposition string     `json:"disposition,omitempty"`
	RequestedAt *time.Time `json:"requestedAt"`
	UpdatedAt   *time.Time `json:"updatedAt"`
	ErrorCode   string     `json:"errorCode,omitempty"`
}

// stopView is st as JSON.
func stopView(st db.AttemptStop) stopJSON {
	return stopJSON{State: st.State, Disposition: st.Disposition, RequestedAt: st.RequestedAt, UpdatedAt: st.UpdatedAt, ErrorCode: st.ErrorCode}
}
