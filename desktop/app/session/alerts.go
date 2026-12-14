package session

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/flexdinesh/stage/desktop/app/alerts"
	"github.com/flexdinesh/stage/desktop/app/target"
)

// AlertSession supplies the exact sign-in that owns a server's native
// notification cursor, including after a desktop restart, and (Teams v1)
// the team it last selected. Each connection rechecks the installation
// and, for a team, the account and its membership first.
func (s *Store) AlertSession(t target.Target) alerts.Session {
	c := s.current(t)
	s.mu.Lock()
	team := c.team
	s.mu.Unlock()
	if c.Value == "" || c.Binding.Endpoint != endpoint(t) {
		return alerts.Session{}
	}
	return alerts.Session{ID: c.Scope, Team: team.Team, Prepare: func(r *http.Request) error {
		if team.Team != 0 {
			account, err := s.verifyTeam(r.Context(), t, c, team.Team)
			switch {
			case errors.Is(err, errUnauthorized), errors.Is(err, errAccessChanged):
				return alerts.ErrAccessEnded
			case errors.Is(err, ErrTeamForbidden), err == nil && account != team.Account:
				return alerts.ErrTeamEnded
			case err != nil:
				return err
			}
		}
		if c.ctx.Err() != nil {
			return alerts.ErrAccessEnded
		}
		tr := t.Transport()
		defer tr.CloseIdleConnections()
		key, err := resolve(r.Context(), t, tr)
		var inaccessible *targetAccessError
		if errors.As(err, &inaccessible) || (err == nil && key != c.Binding) {
			return alerts.ErrAccessEnded
		}
		if err != nil {
			return err
		}
		if c.ctx.Err() != nil {
			return alerts.ErrAccessEnded
		}
		u, _ := url.Parse(key.Canonical)
		r.Host = u.Host
		r.AddCookie(&http.Cookie{Name: cookieName, Value: c.Value})
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(c.ctx, cancel)
		context.AfterFunc(r.Context(), func() { stop(); cancel() })
		*r = *r.WithContext(ctx)
		return nil
	}}
}

// AlertTeamEnded forgets the team a stream of sign-in id lost.
func (s *Store) AlertTeamEnded(t target.Target, id string, team int64) error {
	return s.TeamEnded(t, id, team)
}

// AlertAccessEnded discards only the sign-in rejected by this stream.
func (s *Store) AlertAccessEnded(t target.Target, id string) error {
	c := s.current(t)
	if c.Scope != id || c.Binding.Endpoint != endpoint(t) {
		return nil
	}
	err := s.replace(context.Background(), t, c, credential{})
	if errors.Is(err, errChanged) {
		return nil
	}
	return err
}
