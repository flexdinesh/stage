package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Machine and connection sharing (docs/api.md "Machine and connection
// sharing", #893). Registered only on Teams v1 servers; the registration's
// owner, in person, manages its grants. The team comes from the verified
// request scope, never from the body.

func (s *server) registerGrants(mux *http.ServeMux) {
	route := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, s.authorizeRoute(pattern, humanRoute, routeTeam{class: teamScoped, converted: true},
			func(w http.ResponseWriter, r *http.Request) {
				if err := fn(w, r); err != nil {
					s.writeGrantErr(w, r, err)
				}
			}))
	}
	for _, kind := range []auth.ResourceKind{auth.ResourceMachine, auth.ResourceConnection} {
		prefix := "/api/machines/{id}/grants"
		if kind == auth.ResourceConnection {
			prefix = "/api/connections/{id}/grants"
		}
		route("GET "+prefix, s.listGrants(kind))
		route("PUT "+prefix, s.putGrant(kind))
		route("DELETE "+prefix+"/{grantId}", s.revokeGrant(kind))
		route("GET "+prefix+"/{grantId}/impact", s.grantImpact(kind))
		route("GET "+prefix+"/recipients", s.grantRecipients(kind))
	}
}

type grantResourceJSON struct {
	Kind auth.ResourceKind `json:"kind"`
	ID   int64             `json:"id"`
}

// grantSubjectJSON is a grantee: {"kind":"team"} or {"kind":"member",
// "userId":N}. displayName is set on responses only.
type grantSubjectJSON struct {
	Kind        string `json:"kind"`
	UserID      int64  `json:"userId,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
}

type grantJSON struct {
	ID        int64             `json:"id"`
	Resource  grantResourceJSON `json:"resource"`
	MachineID int64             `json:"machineId"`
	Subject   grantSubjectJSON  `json:"subject"`
	Origin    string            `json:"origin"`
	GrantedBy *int64            `json:"grantedBy"`
	CreatedAt time.Time         `json:"createdAt"`
}

func viewGrant(g auth.Grant) grantJSON {
	subject := grantSubjectJSON{Kind: "team"}
	if g.UserID != 0 {
		subject = grantSubjectJSON{Kind: "member", UserID: g.UserID, DisplayName: g.DisplayName}
	}
	return grantJSON{ID: g.ID, Resource: grantResourceJSON{g.Resource.Kind, g.Resource.ID}, MachineID: g.MachineID, Subject: subject,
		Origin: g.Origin, GrantedBy: g.GrantedBy, CreatedAt: g.CreatedAt}
}

type connectionLossJSON struct {
	ConnectionID int64   `json:"connectionId"`
	Users        []int64 `json:"users"`
}

// accessLossJSON is a revocation's effect: who actually lost use, on which
// connections, and how many active runs the disposition applies to.
type accessLossJSON struct {
	TeamID       int64                `json:"teamId"`
	MachineID    int64                `json:"machineId"`
	Users        []int64              `json:"users"`
	Connections  []connectionLossJSON `json:"connections"`
	AffectedRuns int                  `json:"affectedRuns"`
	Disposition  *string              `json:"disposition"`
}

func viewLoss(l auth.AccessLoss) accessLossJSON {
	out := accessLossJSON{TeamID: l.TeamID, MachineID: l.MachineID, Users: l.Users, Connections: []connectionLossJSON{}, AffectedRuns: len(l.ActiveRuns)}
	if out.Users == nil {
		out.Users = []int64{}
	}
	for _, c := range l.Connections {
		out.Connections = append(out.Connections, connectionLossJSON{c.ConnectionID, c.Users})
	}
	if l.Disposition != auth.DispositionNone {
		d := string(l.Disposition)
		out.Disposition = &d
	}
	return out
}

// grantTarget is the request's resource and verified team. Personal mode
// has no one to share with.
func (s *server) grantTarget(r *http.Request, kind auth.ResourceKind) (auth.Resource, int64, error) {
	if s.Access == nil {
		return auth.Resource{}, 0, auth.ErrResourceUnavailable
	}
	team, ok := teamFrom(r.Context())
	if !ok {
		return auth.Resource{}, 0, auth.ErrTeamForbidden
	}
	id, err := pathID(r)
	if err != nil {
		return auth.Resource{}, 0, auth.ErrResourceUnavailable
	}
	return auth.Resource{Kind: kind, ID: id}, team.ID, nil
}

// listGrants is GET /api/machines/{id}/grants and
// /api/connections/{id}/grants: the resource's own grants.
func (s *server) listGrants(kind auth.ResourceKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		res, team, err := s.grantTarget(r, kind)
		if err != nil {
			return err
		}
		gs, err := s.Access.service.ListGrants(r.Context(), accountActor(r.Context()), team, res)
		if err != nil {
			return err
		}
		out := make([]grantJSON, 0, len(gs))
		for _, g := range gs {
			out = append(out, viewGrant(g))
		}
		writeJSON(w, http.StatusOK, map[string]any{"resource": grantResourceJSON{kind, res.ID}, "grants": out})
		return nil
	}
}

// putGrant is PUT .../grants {subject}: 201 with a new grant, 200 with an
// identical one already present.
func (s *server) putGrant(kind auth.ResourceKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		res, team, err := s.grantTarget(r, kind)
		if err != nil {
			return err
		}
		var in struct {
			Subject struct {
				Kind   string `json:"kind"`
				UserID int64  `json:"userId"`
			} `json:"subject"`
		}
		if err := decodeStrict(r, &in); err != nil {
			return auth.ErrGrantSubject
		}
		var user int64
		switch in.Subject.Kind {
		case "team":
			if in.Subject.UserID != 0 {
				return auth.ErrGrantSubject
			}
		case "member":
			if in.Subject.UserID <= 0 {
				return auth.ErrGrantSubject
			}
			user = in.Subject.UserID
		default:
			return auth.ErrGrantSubject
		}
		g, created, err := s.Access.service.PutGrant(r.Context(), accountActor(r.Context()), team, res, user)
		if err != nil {
			return err
		}
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, viewGrant(g))
		return nil
	}
}

// revokeGrant is DELETE .../grants/{grantId} {disposition?}.
func (s *server) revokeGrant(kind auth.ResourceKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		res, team, err := s.grantTarget(r, kind)
		if err != nil {
			return err
		}
		grant, err := strconv.ParseInt(r.PathValue("grantId"), 10, 64)
		if err != nil || grant <= 0 {
			return auth.ErrGrantUnavailable
		}
		body, err := rawBody(r)
		if err != nil {
			return err
		}
		var in struct {
			Disposition    string `json:"disposition"`
			ImpactRevision string `json:"impactRevision"`
		}
		if len(bytes.TrimSpace(body)) > 0 {
			if err := db.DecodeStrict(body, &in); err != nil {
				return auth.ErrDisposition
			}
		}
		d, err := auth.ParseDisposition(in.Disposition)
		if err != nil {
			return err
		}
		loss, err := s.Access.service.RevokeGrant(r.Context(), accountActor(r.Context()), team, res, grant, d, in.ImpactRevision)
		if err != nil {
			return err
		}
		if loss.Disposition == auth.DispositionStop {
			s.dispatchRunStops(r.Context(), loss.ActiveRuns)
		}
		writeJSON(w, http.StatusOK, map[string]any{"accessLoss": viewLoss(loss)})
		return nil
	}
}

// dispatchRunStops sends the stops a revocation recorded, after its commit
// and without holding the response: each stays pending (and is retried by
// the observation loop) until its harness acknowledges it (#900).
func (s *server) dispatchRunStops(ctx context.Context, runs []store.ActiveRun) {
	if s.Engine == nil || s.Engine.Coordinator == nil || len(runs) == 0 {
		return
	}
	bg := db.WithoutWorkViewer(context.WithoutCancel(ctx))
	go func() {
		for _, run := range runs {
			call, cancel := context.WithTimeout(bg, 30*time.Second)
			if _, err := s.Engine.Coordinator.DispatchStop(call, run.TaskID, run.Attempt); err != nil {
				s.log.Warn("revocation stop", "task", run.TaskID, "attempt", run.Attempt, "err", err)
			}
			cancel()
		}
	}()
}

// impactRunJSON is one affected run as its machine's owner sees it before
// revoking: an opaque handle and the connection, never the work.
type impactRunJSON struct {
	Handle       string `json:"handle"`
	ConnectionID int64  `json:"connectionId"`
}

// grantImpact is GET .../grants/{grantId}/impact: what revoking would do
// now, with the impactRevision a disposition must carry (#900, for #908).
func (s *server) grantImpact(kind auth.ResourceKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		res, team, err := s.grantTarget(r, kind)
		if err != nil {
			return err
		}
		grant, err := strconv.ParseInt(r.PathValue("grantId"), 10, 64)
		if err != nil || grant <= 0 {
			return auth.ErrGrantUnavailable
		}
		impact, err := s.Access.service.GrantImpact(r.Context(), accountActor(r.Context()), team, res, grant)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, viewImpact(impact))
		return nil
	}
}

func viewImpact(impact auth.RevocationImpact) map[string]any {
	runs := []impactRunJSON{}
	for i, run := range impact.Loss.ActiveRuns {
		if i < len(impact.Handles) && impact.Handles[i] != "" {
			runs = append(runs, impactRunJSON{Handle: impact.Handles[i], ConnectionID: run.ConnectionID})
		}
	}
	return map[string]any{"impactRevision": impact.Revision, "accessLoss": viewLoss(impact.Loss), "affectedRuns": len(impact.Loss.ActiveRuns), "runs": runs}
}

type recipientJSON struct {
	UserID      int64  `json:"userId"`
	DisplayName string `json:"displayName"`
}

// grantRecipients is GET .../grants/recipients: the members the owner can
// share with, IDs and display names only.
func (s *server) grantRecipients(kind auth.ResourceKind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		res, team, err := s.grantTarget(r, kind)
		if err != nil {
			return err
		}
		rs, err := s.Access.service.GrantRecipients(r.Context(), accountActor(r.Context()), team, res)
		if err != nil {
			return err
		}
		out := make([]recipientJSON, 0, len(rs))
		for _, rc := range rs {
			out = append(out, recipientJSON(rc))
		}
		writeJSON(w, http.StatusOK, map[string]any{"recipients": out})
		return nil
	}
}

func (s *server) writeGrantErr(w http.ResponseWriter, r *http.Request, err error) {
	var required *auth.DispositionRequiredError
	var stale *auth.ImpactStaleError
	status, code := 0, ""
	switch {
	case errors.As(err, &stale):
		body := viewImpact(stale.Impact)
		body["error"], body["code"] = stale.Error(), "revocation_impact_stale"
		writeJSON(w, http.StatusConflict, body)
		return
	case errors.As(err, &required):
		writeJSON(w, http.StatusConflict, map[string]any{"error": required.Error(), "code": "revocation_disposition_required",
			"affectedRuns": required.ActiveRuns})
		return
	case errors.Is(err, auth.ErrResourceUnavailable):
		status, code = http.StatusNotFound, "resource_unavailable"
	case errors.Is(err, auth.ErrGrantUnavailable):
		status, code = http.StatusNotFound, "grant_unavailable"
	case errors.Is(err, auth.ErrSharingForbidden):
		status, code = http.StatusForbidden, "sharing_forbidden"
	case errors.Is(err, auth.ErrGrantSubject):
		status, code = http.StatusBadRequest, "invalid_subject"
	case errors.Is(err, auth.ErrDisposition):
		status, code = http.StatusBadRequest, "invalid_disposition"
	case errors.Is(err, auth.ErrGrantRetired):
		status, code = http.StatusConflict, "connection_retired"
	case errors.Is(err, auth.ErrTeamForbidden):
		status, code = http.StatusForbidden, "team_forbidden"
	case errors.Is(err, auth.ErrForbidden):
		status, code = http.StatusForbidden, "principal_forbidden"
	default:
		s.writeErr(w, r, err)
		return
	}
	writeJSON(w, status, map[string]string{"error": auth.PublicMessage(err), "code": code})
}
