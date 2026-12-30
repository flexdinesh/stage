package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Stats (docs/api/stats.md): how much work got done in a date range.

const (
	defaultStatsPullRequests = 50
	// noPullRequestState picks pull requests with no recorded state.
	noPullRequestState = "none"
)

func (s *server) statsQuery(r *http.Request) (db.StatsQuery, error) {
	var out db.StatsQuery
	q := r.URL.Query()
	for key, to := range map[string]*time.Time{"from": &out.From, "to": &out.To} {
		at, err := queryTime(q, key, time.UTC)
		if err != nil {
			return out, err
		}
		if at != nil {
			*to = at.UTC()
		}
	}
	project, err := s.projectFilter(r, "project")
	out.ProjectID = project
	return out, err
}

func (s *server) getStats(w http.ResponseWriter, r *http.Request) error {
	q, err := s.statsQuery(r)
	if err != nil {
		return err
	}
	stats, err := s.Store.Stats(r.Context(), q)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, stats)
	return nil
}

func (s *server) listStatsPullRequests(w http.ResponseWriter, r *http.Request) error {
	q, err := s.statsQuery(r)
	if err != nil {
		return err
	}
	params := r.URL.Query()
	state, err := queryPullRequestState(params)
	if err != nil {
		return err
	}
	limit := defaultStatsPullRequests
	if v := strings.TrimSpace(params.Get("limit")); v != "" {
		if limit, err = strconv.Atoi(v); err != nil {
			return db.Invalid("invalid limit %q (want 1..%d)", v, db.MaxPageLimit)
		}
	}
	page, err := s.Store.StatsPullRequests(r.Context(), q, params.Get("repo"), state, limit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, page)
	return nil
}

// queryPullRequestState parses state: nil for any, "" for none recorded.
func queryPullRequestState(q url.Values) (*string, error) {
	v := strings.TrimSpace(q.Get("state"))
	switch {
	case v == "":
		return nil, nil
	case v == noPullRequestState:
		return new(string), nil
	case !slices.Contains(contract.PullRequestStates, contract.PullRequestState(v)):
		return nil, db.Invalid("invalid state %q (want draft|open|merged|closed|none)", v)
	}
	return &v, nil
}
