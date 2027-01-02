package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// GatewayPrefix is the worker route a worker's agent gateway forwards its
// local /api and /mcp requests to: <GatewayPrefix>/api/... and
// <GatewayPrefix>/mcp (docs/runtime.md "Agent gateway").
const GatewayPrefix = workerchan.GatewayPath

// gatewayAdmits reports whether a machine token may reach the /api route
// that serves r: only routes registered for agents. Human, passive, admin
// and unclassified routes are refused, so a new route is closed to workers
// until it is registered as an agent route. The cases are the exceptions.
func (s *server) gatewayAdmits(r *http.Request) bool {
	_, pattern := s.mux.Handler(r)
	switch pattern {
	case "GET /api/health", "GET /api/auth/status":
		// Public status outside the audience policy: the CLI on a worker
		// reads both to check the server and its access mode.
		return true
	case "/api/":
		// Unknown paths and methods keep their own answer.
		return true
	case "POST /api/project-groups/membership":
		// An agent route everywhere else, never for a machine token.
		return false
	}
	return s.routes[pattern].audience == agentRoute
}

// workerGateway is <GatewayPrefix>/{rest...}: serves a request a worker's
// agent gateway forwarded, as the same request on this server's /api or
// /mcp, with the token's machine as the forwarding machine on ctx
// (db.WithMachine: writes record it as source_machine_id). The worker
// route already checked the API version and the token; the origin policy
// ran on the outer request.
func (s *server) workerGateway(w http.ResponseWriter, r *http.Request) error {
	id, ok := workerMachineID(r.Context())
	if !ok {
		return db.ErrInvalidMachineToken
	}
	// Provenance stays within the token's own registration (#894).
	ctx := db.WithScopedMachine(r.Context(), id)
	ctx = principal.With(ctx, principal.Actor{Kind: principal.Agent, MachineID: id})
	if s.Access != nil {
		token := bearer(r)
		proof := r.Header.Values(workerchan.PrivateGatewayHeader)
		if len(proof) != 1 || !workerchan.ValidPrivateGatewayProof(token, proof[0]) {
			accessError(w, http.StatusForbidden, "private_gateway_required", "Update the worker and connect through its private Stage socket.")
			return nil
		}
		ctx = withGatewayCheck(ctx, func(ctx context.Context) error {
			_, err := s.Store.AuthenticateMachine(ctx, token)
			return err
		})
		// An agent credential the private gateway forwarded acts
		// for its account in the registration's team, beside the machine
		// proof checked above (#902).
		var err error
		if ctx, err = s.Access.machineAgentCredential(ctx, r, id); err != nil {
			writeAgentCredentialError(w, err)
			return nil
		}
	}
	rest := strings.TrimPrefix(r.URL.Path, GatewayPrefix)
	inner := r.Clone(ctx)
	inner.Header.Del("Authorization")
	inner.Header.Del(workerchan.PrivateGatewayHeader)
	inner.Header.Del(principal.AgentCredentialHeader)
	inner.URL.Path = rest
	if inner.URL.RawPath != "" {
		if raw, ok := strings.CutPrefix(inner.URL.RawPath, GatewayPrefix); ok {
			inner.URL.RawPath = raw
		} else {
			writeError(w, http.StatusNotFound, "not found")
			return nil
		}
	}
	inner.RequestURI = inner.URL.RequestURI()
	switch {
	case rest == "/mcp" && s.MCP != nil:
		// The MCP SDK refuses a non-loopback Host on a loopback listener
		// (DNS rebinding); this request already passed the origin policy
		// and bearer auth, and may arrive through a local reverse proxy.
		inner = inner.WithContext(context.WithValue(inner.Context(), http.LocalAddrContextKey, nil))
		s.MCP.ServeHTTP(w, inner)
	case strings.HasPrefix(rest, WorkerPrefix) || !strings.HasPrefix(rest, "/api/"):
		writeError(w, http.StatusNotFound, "not found")
	default:
		if !s.gatewayAdmits(inner) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "This operation requires the Stage UI or a human CLI session on the main server.", "code": "gateway_forbidden"})
			return nil
		}
		s.mux.ServeHTTP(w, inner)
	}
	return nil
}
