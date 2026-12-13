package api

import (
	"net/http"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// meView is GET /api/me on a Teams v1 server: the account plus whether it
// holds instance authority, which grants no team access.
type meView struct {
	accountView
	InstanceAdmin bool `json:"instanceAdmin"`
}

// me returns the caller's profile. Other people's work uses the public
// display-name projection on actor records. It needs no team membership.
func (s *server) me(w http.ResponseWriter, r *http.Request) error {
	if c, ok := credentialFrom(r.Context()); ok {
		view := viewAccount(c.identity.Account)
		if s.Teams.Enabled() {
			writeJSON(w, http.StatusOK, meView{view, !s.Access.Pending() && view.Role == store.RoleAdmin})
			return nil
		}
		writeJSON(w, http.StatusOK, view)
		return nil
	}
	u, err := s.Store.GetUser(r.Context(), db.ActingUser(r.Context()))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, u)
	return nil
}
