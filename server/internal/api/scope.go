package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Teams v1 request scope (docs/api.md "Team selection",
// docs/adr/0033-teams-v1.md "Wire contract", #892). Only a server that
// selected Teams v1 resolves it; legacy servers ignore every selector.

// TeamHeader carries a client's team selection on scoped REST and HTTP MCP.
const TeamHeader = "Stage-Team-Id"

// teamQuery is the selector for the enumerated GETs a browser issues
// without custom headers (native EventSource, <img>, downloads).
const teamQuery = "teamId"

// teamClass is what a route needs of the team selection.
type teamClass uint8

const (
	// teamUnclassified denies on Teams servers: every route declares one
	// of the classes below.
	teamUnclassified teamClass = iota
	// teamNone is account, bootstrap and instance routes: they neither
	// require nor honor a selection.
	teamNone
	// teamPath is team administration under /api/teams/{teamId} and
	// /api/admin/teams/{teamId}: the path names the team.
	teamPath
	// teamScoped is product REST: the Stage-Team-Id header.
	teamScoped
	// teamQueried is a scoped GET that also accepts ?teamId=.
	teamQueried
)

func (c teamClass) String() string {
	return [...]string{"unclassified", "none", "path", "scoped", "query"}[c]
}

// routeTeam is a route's team class. converted marks a product route whose
// data is team-scoped; an unconverted route admits only the default team,
// whose data every pre-Teams route serves.
type routeTeam struct {
	class     teamClass
	converted bool
}

// teamSource says where a request's team came from.
type teamSource uint8

const (
	teamFromSelector teamSource = iota + 1
	teamFromSole
	teamFromAgentBinding
	teamFromMachine
	teamFromPersonal
)

// requestTeam is a request's verified team. It is immutable once admitted:
// nested in-process dispatch (MCP tools, the agent gateway) reuses it and
// can never switch it. Role is empty for machine agents and personal mode.
type requestTeam struct {
	ID      int64
	Name    string
	Role    store.TeamRole
	Default bool
	Source  teamSource
}

type teamKey struct{}

// withTeam pins ctx to its verified team, and binds the storage work viewer
// (docs/storage.md "Visible work", #896) to that team and the account the
// request acts for: the credential's account (an agent credential with its
// membership generation), personal mode's user, or none for a machine
// agent (Team work only). Only Teams servers call it.
func withTeam(ctx context.Context, t requestTeam) context.Context {
	ctx = context.WithValue(ctx, teamKey{}, t)
	v := db.WorkViewer{TeamID: t.ID}
	if c, ok := credentialFrom(ctx); ok {
		v.AccountID = c.identity.Account.ID
		if c.identity.Session.Audience == store.SessionAgent {
			v.Agent, v.Generation = true, c.identity.Session.MembershipGeneration
		}
	} else if actor, ok := principal.From(ctx); ok && actor.Kind == principal.Personal {
		v.AccountID = actor.AccountID
	}
	return db.WithWorkViewer(ctx, v)
}

// teamFrom is the request's verified team, set only on Teams servers for
// scoped routes.
func teamFrom(ctx context.Context) (requestTeam, bool) {
	t, ok := ctx.Value(teamKey{}).(requestTeam)
	return t, ok
}

var errInvalidTeam = errors.New("invalid team selector")

// parseTeamID accepts one positive decimal integer: digits only, no sign,
// spaces or list.
func parseTeamID(s string) (int64, bool) {
	if s == "" || len(s) > 19 {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// teamSelector is the request's selection for class: zero when none was
// sent. A repeated, malformed or disagreeing selector is errInvalidTeam.
// The query counts only on teamQueried routes, the path only on teamPath.
func teamSelector(r *http.Request, class teamClass) (int64, error) {
	var raw []string
	header := r.Header.Values(TeamHeader)
	if len(header) > 1 {
		return 0, errInvalidTeam
	}
	raw = append(raw, header...)
	if class == teamQueried {
		q := r.URL.Query()[teamQuery]
		if len(q) > 1 {
			return 0, errInvalidTeam
		}
		raw = append(raw, q...)
	}
	if class == teamPath {
		raw = append(raw, r.PathValue("teamId"))
	}
	var selected int64
	for _, v := range raw {
		id, ok := parseTeamID(v)
		if !ok || selected != 0 && id != selected {
			return 0, errInvalidTeam
		}
		selected = id
	}
	return selected, nil
}

// pathTeam is the {teamId} of a team administration route, already
// validated by authorize.
func pathTeam(r *http.Request) int64 {
	id, _ := parseTeamID(r.PathValue("teamId"))
	return id
}

func writeTeamError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errInvalidTeam):
		accessError(w, http.StatusBadRequest, "invalid_team", "Send one positive team ID.")
	case errors.Is(err, auth.ErrTeamRequired):
		accessError(w, http.StatusBadRequest, "team_required", auth.PublicMessage(auth.ErrTeamRequired))
	case errors.Is(err, auth.ErrTeamForbidden), errors.Is(err, auth.ErrForbidden):
		accessError(w, http.StatusForbidden, "team_forbidden", auth.PublicMessage(auth.ErrTeamForbidden))
	default:
		writeAccessError(w, err)
	}
}

// resolveTeam admits an authenticated request to its team for route rt on
// a Teams server. It returns ctx unchanged for routes that need no team.
func (a *Access) resolveTeam(ctx context.Context, r *http.Request, rt routeTeam) (context.Context, error) {
	switch rt.class {
	case teamNone:
		return ctx, nil
	case teamUnclassified:
		return ctx, auth.ErrTeamForbidden
	}
	selected, err := teamSelector(r, rt.class)
	if err != nil || rt.class == teamPath {
		// Team administration decides membership and role in the
		// service from the path's team.
		return ctx, err
	}
	team, err := a.verifyTeam(ctx, selected)
	if err != nil {
		return ctx, err
	}
	if !rt.converted && !team.Default {
		return ctx, auth.ErrTeamForbidden
	}
	return a.withConnectionUse(withTeam(ctx, team), team), nil
}

// withConnectionUse binds the storage connection use evaluator (#895) for a
// shared Teams request: an account's effective access, or a worker-gateway
// machine agent's own registration. Personal mode binds none.
func (a *Access) withConnectionUse(ctx context.Context, t requestTeam) context.Context {
	if _, ok := credentialFrom(ctx); ok {
		return db.WithConnectionUse(ctx, a.service.ConnectionUse(accountActor(ctx), t.ID))
	}
	if actor, _ := principal.From(ctx); actor.Kind == principal.Agent && actor.MachineID != 0 && actor.AccountID == 0 {
		return db.WithConnectionUse(ctx, auth.MachineConnectionUse(t.ID, actor.MachineID))
	}
	return ctx
}

// verifyTeam resolves (or, for nested dispatch, rechecks) the team of the
// admitted principal in ctx. A selector never switches an admitted team.
func (a *Access) verifyTeam(ctx context.Context, selected int64) (requestTeam, error) {
	if pinned, ok := teamFrom(ctx); ok {
		if selected != 0 && selected != pinned.ID {
			return requestTeam{}, auth.ErrTeamForbidden
		}
		selected = pinned.ID
	}
	actor, _ := principal.From(ctx)
	c, account := credentialFrom(ctx)
	if !account {
		if actor.Kind != principal.Agent || actor.MachineID == 0 || actor.AccountID != 0 {
			return requestTeam{}, auth.ErrTeamForbidden
		}
		// A machine agent acts in its own registration's team (#894).
		t, err := a.service.MachineTeam(ctx, actor.MachineID)
		if err == nil && selected != 0 && selected != t.TeamID {
			err = auth.ErrTeamForbidden
		}
		return requestTeam{ID: t.TeamID, Name: t.TeamName, Default: t.Default, Source: teamFromMachine}, err
	}
	actorOf := auth.Actor{UserID: c.identity.Account.ID, Audience: c.identity.Session.Audience}
	t, err := a.service.ResolveRequestTeam(ctx, actorOf, c.token, selected)
	if err != nil {
		return requestTeam{}, err
	}
	source := teamFromSelector
	switch {
	case actorOf.Audience == store.SessionAgent:
		source = teamFromAgentBinding
	case selected == 0:
		source = teamFromSole
	}
	if pinned, ok := teamFrom(ctx); ok {
		source = pinned.Source
	}
	return requestTeam{ID: t.TeamID, Name: t.TeamName, Role: t.Role, Default: t.Default, Source: source}, nil
}

// personalTeam is personal mode's implicit default team on a Teams server.
func (s *server) personalTeam(ctx context.Context) (requestTeam, error) {
	var t requestTeam
	err := s.Store.ReadAccess(ctx, func(r store.Access) error {
		def, err := r.DefaultTeam(ctx)
		t = requestTeam{ID: def.ID, Name: def.Name, Role: store.TeamAdmin, Default: true, Source: teamFromPersonal}
		return err
	})
	return t, err
}
