// Package api is the REST API under /api (contract: docs/api.md).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/coordinator"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/flexdinesh/stage/server/internal/engine"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/instance"
	"github.com/flexdinesh/stage/server/internal/instructions"
	"github.com/flexdinesh/stage/server/internal/machineload"
	"github.com/flexdinesh/stage/server/internal/notify"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/skills"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Deps are the API's collaborators.
type Deps struct {
	Secrets *secretuse.Service
	// Elevated runs approved commands on machines (ADR 0048).
	Elevated *elevated.Service
	Config   config.Config
	Store    *db.Store
	Engine   *engine.Engine
	Push     *notify.Notifier
	Logger   *slog.Logger
	// Inbox wakes GET /api/notifications/stream (nil = a private hub).
	Inbox *notify.Hub
	// Instance identifies the running server in GET /api/health (zero in
	// tests).
	Instance instance.Meta
	// OnTreeChange is called after a tree mutation (needs, run by,
	// membership) so the release runner reconciles now; nil = no-op. Must
	// not block.
	OnTreeChange func()
	// Connectors is the connection setup per machine and connected harness
	// kind (fixed; used when LiveConnectors is nil).
	Connectors harness.Connectors
	// LiveConnectors indexes the connection setups of the machines hosted
	// now (remote machines join and leave while the server runs).
	LiveConnectors func() harness.Connectors
	// Harnesses is the server's fixed harness composition (nil: none).
	Harnesses *harness.Registry
	// Channels is the worker channel hub (nil: a private hub that
	// persists presence through Store).
	Channels *workerchan.Hub
	// Load holds each machine's load (nil: a private tracker fed by
	// Channels only).
	Load *machineload.Tracker
	// MCP is the streamable HTTP MCP handler (no origin policy of its own)
	// that worker agent gateways reach through GatewayPrefix/mcp (nil: 404).
	MCP http.Handler
	// Access is nil in personal mode. Shared routes and in-process MCP
	// dispatch use this same policy.
	Access *Access
	// InstallationID is the installation discovered at runtime startup.
	InstallationID string
	// Machines hosts remote machines as they join and are removed (nil:
	// none are hosted).
	Machines MachineHosts
	// Updates assesses and updates workers (nil: one without GitHub, on
	// Channels, for this binary's build).
	Updates *updates.Service
	// Skill manages the Stage skill of the local machine's agents (nil: not
	// managed here).
	Skill *agentskill.Manager
	// Packages lists the packages of the main server's own machine (ADR 0051).
	Packages func(context.Context) []packages.Status
	// Instructions brings people's shared instructions to their machines
	// (nil: one on Channels that leaves the local machine alone).
	Instructions *instructions.Service
	// Skills keeps people's shared skills and brings them to their machines
	// (nil: as Instructions).
	Skills *skills.Service
}

// MachineHosts follows the remote machines the server hosts
// (remote.Hosts).
type MachineHosts interface {
	Join(machineID int64)
	Leave(machineID int64)
}

// connectors is the connection setup per machine and kind now.
func (s *server) connectors() harness.Connectors {
	if s.LiveConnectors != nil {
		return s.LiveConnectors()
	}
	return s.Connectors
}

// registry is Harnesses, or an empty registry.
func (s *server) registry() *harness.Registry {
	if s.Harnesses == nil {
		return harness.MustRegistry()
	}
	return s.Harnesses
}

type server struct {
	Deps
	log *slog.Logger
	// mux is the /api route table (what the agent gateway route serves).
	mux            *http.ServeMux
	setupMutations sync.Map
	// routes records each authorized pattern's audience and team class
	// (docs/api.md "Team selection").
	routes  map[string]routeInfo
	desktop *desktopApps
}

// routeInfo is one authorized route's audience and, separately, what it
// needs of the team selection.
type routeInfo struct {
	audience routeScope
	team     routeTeam
}

// accountRoutes are the product-router routes that neither require nor
// honor a team: the caller's own account and agent setup.
var accountRoutes = map[string]bool{
	"GET /api/me":          true,
	"GET /api/agent-setup": true,
	// The caller's own shared instructions (ADR 0052).
	"GET /api/instructions": true,
	"PUT /api/instructions": true,
	// The caller's own shared skills (ADR 0052).
	"GET /api/skills":              true,
	"POST /api/skills":             true,
	"POST /api/skills/find":        true,
	"POST /api/skills/check":       true,
	"GET /api/skills/{id}/changes": true,
	"POST /api/skills/{id}/apply":  true,
	"DELETE /api/skills/{id}":      true,
	// The caller's own desktop app (docs/api/desktop.md).
	"GET /api/desktop":               true,
	"POST /api/desktop/opens":        true,
	"GET /api/desktop/opens/{code}":  true,
	"POST /api/desktop/opens/{code}": true,
	// Presence is per account (docs/api.md "Presence"); a shared push
	// reference resolves in its binding's team (#903), never a selection.
	"POST /api/presence":      true,
	"POST /api/push/delivery": true,
}

// queryRoutes are the scoped GETs that browsers issue without custom
// headers, so they also take ?teamId= (ADR 0033 "Wire contract").
var queryRoutes = map[string]bool{
	"GET /api/projects/{id}/events": true,
	"GET /api/notifications/stream": true,
	"GET /api/attachments/{id}":     true,
}

// convertedRoutes are the product routes whose data is team-scoped (ADR
// 0033): tasks, trees and schedules, read and changed under the request's
// work viewer (#896), their evidence and references (#897), and the team
// catalog (#895), direct starts with the capabilities and connection
// resolution a start needs (#898), authorized at their destination, and
// live sessions (#900): activity, requests, queue, messages, attempt
// sessions, session actions, session context, launch links, task stop
// and discard, decided per run attempt (the initiator reads and
// interacts, their agents read, the registration's owner only stops),
// and tree targets on usable connections. Routes not listed admit only
// the default team, still behind the visibility guard (workGuard).
var convertedRoutes = map[string]bool{
	"GET " + secretPath + "/support":         true,
	"POST " + secretPath:                     true,
	"GET " + secretPath + "/{ref}":           true,
	"POST " + secretPath + "/{ref}/propose":  true,
	"GET " + secretPath + "/vault":           true,
	"POST " + secretPath + "/vault":          true,
	"GET " + secretPath + "/reviews":         true,
	"POST " + secretPath + "/{ref}/decision": true,

	"POST /api/elevated":               true,
	"GET /api/elevated/{id}":           true,
	"POST /api/elevated/{id}/decision": true,
	"POST /api/elevated/{id}/reply":    true,
	"POST /api/elevated/{id}/stop":     true,
	"GET /api/tasks/{id}/elevated":     true,
	"GET /api/machines/{id}/elevated":  true,
	"POST /api/machines/{id}/elevated": true,
	"GET /api/machines/{id}/packages":  true,

	"GET /api/tasks":                         true,
	"POST /api/tasks":                        true,
	"GET /api/tasks/ready":                   true,
	"POST /api/tasks/claim-next":             true,
	"GET /api/tasks/{id}":                    true,
	"GET /api/tasks/{id}/completion-preview": true,
	"POST /api/tasks/{id}/complete":          true,
	"POST /api/tasks/{id}/reopen":            true,
	"POST /api/tasks/{id}/close":             true,
	"PATCH /api/tasks/{id}":                  true,
	"DELETE /api/tasks/{id}":                 true,
	"POST /api/tasks/{id}/claim":             true,
	"POST /api/tasks/{id}/claim/sessions":    true,
	"POST /api/tasks/{id}/report":            true,
	"POST /api/tasks/{id}/notify":            true,
	"POST /api/tasks/{id}/release":           true,
	"PATCH /api/tasks/{id}/work":             true,
	"POST /api/tasks/{id}/duplicate":         true,
	"POST /api/tasks/{id}/archive":           true,
	"POST /api/tasks/{id}/unarchive":         true,
	"PUT /api/tasks/{id}/needs":              true,
	"GET /api/trees":                         true,
	"POST /api/trees":                        true,
	"GET /api/trees/{id}":                    true,
	"PATCH /api/trees/{id}":                  true,
	"DELETE /api/trees/{id}":                 true,
	"POST /api/trees/{id}/dissolve":          true,
	"POST /api/trees/{id}/complete":          true,
	"POST /api/trees/{id}/close":             true,
	"POST /api/trees/{id}/reopen":            true,
	"POST /api/trees/{id}/archive":           true,
	"POST /api/trees/{id}/unarchive":         true,
	"POST /api/trees/{id}/tasks":             true,
	"DELETE /api/trees/{id}/tasks/{taskId}":  true,
	"GET /api/schedules":                     true,
	"POST /api/schedules":                    true,
	"POST /api/schedules/preview":            true,
	"GET /api/schedules/{id}":                true,
	"PATCH /api/schedules/{id}":              true,
	"DELETE /api/schedules/{id}":             true,
	"POST /api/schedules/{id}/run":           true,
	// Direct starts (#898): visible work and an accessible destination.
	"POST /api/tasks/{id}/start":  true,
	"POST /api/trees/{id}/start":  true,
	"POST /api/trees/{id}/pause":  true,
	"POST /api/trees/{id}/resume": true,
	// Automation confirmation (#899): visible work and the confirming
	// member's start at its destination.
	"POST /api/tasks/{id}/resume-automation":           true,
	"POST /api/schedules/{id}/resume-automation":       true,
	"GET /api/connections/{connectionId}/capabilities": true,
	"GET /api/connections/resolve":                     true,
	// Live sessions (#900): each operation is authorized on the run
	// attempt that owns the session before any adapter is reached.
	"GET /api/tasks/{id}/activity":                              true,
	"GET /api/tasks/{id}/requests":                              true,
	"POST /api/tasks/{id}/requests/{rid}":                       true,
	"GET /api/tasks/{id}/queue":                                 true,
	"DELETE /api/tasks/{id}/queue/{qid}":                        true,
	"POST /api/tasks/{id}/queue/{qid}/steer":                    true,
	"PATCH /api/tasks/{id}/queue/{qid}":                         true,
	"POST /api/tasks/{id}/queue/{qid}/move":                     true,
	"POST /api/tasks/{id}/messages":                             true,
	"GET /api/tasks/{id}/sessions/{attempt}":                    true,
	"POST /api/tasks/{id}/stop":                                 true,
	"POST /api/tasks/{id}/pause":                                true,
	"POST /api/tasks/{id}/resume":                               true,
	"POST /api/tasks/{id}/discard-run":                          true,
	"POST /api/tasks/{id}/launch-link/preview":                  true,
	"POST /api/tasks/{id}/launch-link":                          true,
	"GET /api/tasks/{id}/actions":                               true,
	"POST /api/tasks/{id}/actions/{action}":                     true,
	"GET /api/connections/{connectionId}/sessions/{id}/context": true,
	"POST /api/trees/{id}/target":                               true,
	// Evidence and references (#897): journals, images and refs follow the
	// visibility of the work they belong to.
	"GET /api/tasks/{id}/journal":  true,
	"POST /api/tasks/{id}/journal": true,
	"GET /api/trees/{id}/journal":  true,
	"POST /api/trees/{id}/journal": true,
	"GET /api/journal/{id}":        true,
	"POST /api/uploads":            true,
	"GET /api/attachments/{id}":    true,
	"DELETE /api/attachments/{id}": true,
	"GET /api/refs/resolve":        true,
	// Team catalog (#895): projects, groups, inventory, sync, workspace add,
	// snippets and the team default connection.
	"GET /api/projects":                               true,
	"POST /api/projects":                              true,
	"GET /api/projects/{id}":                          true,
	"PATCH /api/projects/{id}":                        true,
	"GET /api/projects/{id}/icon/{key}":               true,
	"GET /api/projects/{id}/icon.png":                 true,
	"PUT /api/projects/{id}/icon":                     true,
	"GET /api/projects/{id}/events":                   true,
	"GET /api/project-groups":                         true,
	"GET /api/project-groups/{id}":                    true,
	"POST /api/project-groups/membership":             true,
	"POST /api/sync":                                  true,
	"GET /api/connections/{connectionId}/workspaces":  true,
	"POST /api/connections/{connectionId}/workspaces": true,
	"GET /api/connections/{connectionId}/directories": true,
	"GET /api/snippets":                               true,
	"POST /api/snippets":                              true,
	"GET /api/snippets/{id}":                          true,
	"PATCH /api/snippets/{id}":                        true,
	"DELETE /api/snippets/{id}":                       true,
	// Notes (ADR 0043).
	"GET /api/notes":                          true,
	"POST /api/notes":                         true,
	"GET /api/notes/{id}":                     true,
	"PATCH /api/notes/{id}":                   true,
	"DELETE /api/notes/{id}":                  true,
	"POST /api/notes/{id}/tick":               true,
	"GET /api/stats":                          true,
	"GET /api/stats/pull-requests":            true,
	"GET /api/preferences":                    true,
	"PUT /api/preferences/default-connection": true,
	// Worker registrations and harness setup (#894): each team pairs,
	// lists and sets up its own registrations under its #893 access.
	// Launch, capabilities and resolution are converted with direct
	// starts (#898).
	"GET /api/machines":                                         true,
	"GET /api/capacity":                                         true,
	"GET /api/machines/removed":                                 true,
	"POST /api/machines/pairings":                               true,
	"GET /api/machines/{scope}/{id}":                            true,
	"DELETE /api/machines/pairings/{id}":                        true,
	"GET /api/machines/enrollment-keys":                         true,
	"POST /api/machines/enrollment-keys":                        true,
	"DELETE /api/machines/enrollment-keys/{id}":                 true,
	"GET /api/machines/{id}":                                    true,
	"PATCH /api/machines/{id}":                                  true,
	"DELETE /api/machines/{id}":                                 true,
	"POST /api/machines/{id}/ping":                              true,
	"POST /api/machines/{id}/update":                            true,
	"POST /api/machines/{id}/skill":                             true,
	"GET /api/machines/{id}/instructions":                       true,
	"PATCH /api/machines/{id}/instructions":                     true,
	"POST /api/machines/{id}/instructions/use":                  true,
	"GET /api/machines/{id}/instructions/files":                 true,
	"GET /api/machines/{id}/skills":                             true,
	"PUT /api/machines/{id}/skills/{skill}":                     true,
	"DELETE /api/machines/{id}/skills/{skill}":                  true,
	"POST /api/machines/{id}/skills/{skill}/use":                true,
	"GET /api/machines/{id}/load":                               true,
	"GET /api/machines/{id}/load/history":                       true,
	"GET /api/machines/{id}/runs":                               true,
	"GET /api/machines/{id}/sessions":                           true,
	"POST /api/machines/{id}/runs/{handle}/stop":                true,
	"GET /api/harnesses":                                        true,
	"GET /api/harnesses/{kind}/status":                          true,
	"PUT /api/harnesses/{kind}/settings":                        true,
	"POST /api/harnesses/{kind}/actions/{action}":               true,
	"DELETE /api/harnesses/{kind}/connection":                   true,
	"GET /api/machines/{id}/harnesses":                          true,
	"GET /api/machines/{id}/harnesses/{kind}/status":            true,
	"PUT /api/machines/{id}/harnesses/{kind}/settings":          true,
	"POST /api/machines/{id}/harnesses/{kind}/actions/{action}": true,
	"DELETE /api/machines/{id}/harnesses/{kind}/connection":     true,
	"GET /api/connections":                                      true,
	"PUT /api/connections/{connectionId}/auto-complete":         true,
	"PUT /api/connections/{connectionId}/new-task-config":       true,
	"GET /api/connections/{connectionId}/facts":                 true,
	"DELETE /api/connections/{connectionId}":                    true,
	"POST /api/connections/{connectionId}/observations":         true,
	"GET /api/connections/{id}/actions":                         true,
	"POST /api/connections/{id}/actions/{action}":               true,
	// Inbox, stream, badge and push (#903): each request reads and changes
	// only the entries of its team its account sees; a device delivers for
	// the one team it was enabled in. Notification filters stay global.
	"GET /api/notifications":             true,
	"GET /api/notifications/groups":      true,
	"POST /api/notifications/read":       true,
	"GET /api/notifications/unread-tags": true,
	"GET /api/notifications/stream":      true,
	"GET /api/badge":                     true,
	"GET /api/push/config":               true,
	"POST /api/push/subscriptions":       true,
	"DELETE /api/push/subscriptions":     true,
	"POST /api/push/subscriptions/check": true,
	"POST /api/push/test":                true,
	"PUT /api/preferences/notifications": true,
}

// workRouteKind is the work a route's {id} names (tasks, trees, schedules,
// notes), "" for other routes.
func workRouteKind(pattern string) db.WorkKind {
	_, path, _ := strings.Cut(pattern, " ")
	for prefix, kind := range map[string]db.WorkKind{
		"/api/tasks/{id}":     db.WorkTask,
		"/api/trees/{id}":     db.WorkTree,
		"/api/schedules/{id}": db.WorkSchedule,
		"/api/notes/{id}":     db.WorkNote,
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return kind
		}
	}
	return ""
}

// workGuard answers a work route whose {id} the request's work viewer may
// not see with the response an absent ID gets, before the handler runs
// (storage rechecks inside each transaction).
func (s *server) workGuard(kind db.WorkKind, next func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	if kind == "" {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := db.WorkViewerFrom(r.Context()); ok {
			id, err := pathID(r)
			if err != nil {
				return err
			}
			if _, err := s.Store.VisibleWork(r.Context(), kind, id); err != nil {
				return err
			}
		}
		return next(w, r)
	}
}

// authorizeRoute records a route's classification and authorizes it.
func (s *server) authorizeRoute(pattern string, scope routeScope, rt routeTeam, next http.HandlerFunc) http.HandlerFunc {
	s.routes[pattern] = routeInfo{scope, rt}
	return s.authorize(scope, rt, next)
}

// NewRouter returns the /api handler.
func NewRouter(deps Deps) http.Handler {
	_, h := newRouter(deps)
	return h
}

// newRouter builds the server and its /api handler.
func newRouter(deps Deps) (*server, http.Handler) {
	s := &server{Deps: deps, log: deps.Logger, desktop: newDesktopApps()}
	if s.log == nil {
		s.log = slog.Default()
	}
	if s.Inbox == nil {
		s.Inbox = notify.NewHub(context.Background())
	}
	if s.Channels == nil {
		s.Channels = newChannelHub(context.Background(), s.Store)
	}
	if s.Load == nil {
		s.Load = machineload.NewTracker(nil)
		RecordMachineLoad(s.Channels, s.Load)
	}
	s.Channels.SetHarnessKinds(s.registry().Kinds())
	if s.Updates == nil {
		s.Updates = NewUpdates(s.Store, s.Channels, updates.Build{}, nil, nil, s.log)
	}
	if s.Instructions == nil {
		s.Instructions = instructions.New(s.Store, s.Channels, nil, s.log)
	}
	if s.Skills == nil {
		s.Skills = skills.New(s.Store, s.Channels, nil, nil, s.log)
	}
	if s.Engine != nil {
		s.Engine.Coordinator.SetFleet(fleet{s})
	}
	mux := http.NewServeMux()
	s.mux = mux
	s.routes = map[string]routeInfo{}
	handle := func(scope routeScope, pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		rt := routeTeam{class: teamScoped, converted: convertedRoutes[pattern]}
		fn = s.workGuard(workRouteKind(pattern), fn)
		switch {
		case accountRoutes[pattern]:
			rt.class = teamNone
		case queryRoutes[pattern]:
			rt.class = teamQueried
		}
		mux.HandleFunc(pattern, s.authorizeRoute(pattern, scope, rt, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				s.writeErr(w, r, err)
			}
		}))
	}
	h := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		handle(humanRoute, pattern, fn)
	}
	agent := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		handle(agentRoute, pattern, func(w http.ResponseWriter, r *http.Request) error {
			r = s.withCaller(r)
			if err := callerRefused(r); err != nil {
				return err
			}
			return fn(w, r)
		})
	}
	passive := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		handle(passiveHumanRoute, pattern, fn)
	}
	admin := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		handle(adminRoute, pattern, fn)
	}

	s.registerAuth(mux)
	agent("GET "+secretPath+"/support", s.secrets)
	agent("POST "+secretPath, s.secrets)
	agent("GET "+secretPath+"/{ref}", s.secrets)
	agent("POST "+secretPath+"/{ref}/propose", s.secrets)
	passive("GET "+secretPath+"/vault", s.secrets)
	h("POST "+secretPath+"/vault", s.secrets)
	passive("GET "+secretPath+"/reviews", s.secrets)
	h("POST "+secretPath+"/{ref}/decision", s.secrets)
	agent("POST /api/elevated", s.askElevated)
	agent("GET /api/elevated/{id}", s.awaitElevated)
	h("POST /api/elevated/{id}/decision", s.decideElevated)
	h("POST /api/elevated/{id}/reply", s.replyElevated)
	h("POST /api/elevated/{id}/stop", s.stopElevated)
	passive("GET /api/tasks/{id}/elevated", s.taskElevated)
	passive("GET /api/machines/{id}/elevated", s.machineElevated)
	h("POST /api/machines/{id}/elevated", s.runElevated)
	passive("GET /api/machines/{id}/packages", s.machinePackages)

	s.registerGrants(mux)
	mux.HandleFunc("GET /api/health", s.accessHealth)
	h("GET /api/me", s.me)
	h("GET /api/agent-setup", s.agentSetup)
	h("GET /api/desktop", s.desktopApp)
	h("POST /api/desktop/opens", s.openInDesktop)
	h("GET /api/desktop/opens/{code}", s.desktopOpened)
	h("POST /api/desktop/opens/{code}", s.confirmDesktopOpen)

	h("POST /api/sync", s.runSync)

	agent("GET /api/projects", s.listProjects)
	agent("GET /api/project-groups", s.listProjectGroups)
	agent("GET /api/project-groups/{id}", s.getProjectGroup)
	agent("POST /api/project-groups/membership", s.editProjectGroup)
	h("GET /api/shared-paths", removedRoute("GET /api/connections/{connectionId}/workspaces"))
	h("PUT /api/shared-paths", removedRoute("POST /api/project-groups/membership"))
	h("POST /api/projects/{id}/bindings/{connectionId}/match", removedRoute("GET /api/connections/{connectionId}/workspaces"))
	agent("POST /api/projects", s.createProject)
	agent("GET /api/projects/{id}", s.getProject)
	agent("PATCH /api/projects/{id}", s.updateProject)
	h("GET /api/projects/{id}/icon/{key}", s.projectIconImage)
	h("GET /api/projects/{id}/icon.png", s.projectIconPNG)
	h("PUT /api/projects/{id}/icon", s.setProjectIcon)
	h("PUT /api/projects/{id}/binding", removedRoute("POST /api/project-groups/membership"))
	h("DELETE /api/projects/{id}/binding", removedRoute("POST /api/project-groups/membership"))
	h("DELETE /api/projects/{id}/bindings/{bindingId}", removedRoute("POST /api/project-groups/membership"))
	h("PUT /api/projects/{id}/bindings/{bindingId}/primary", removedRoute("an explicit connectionId and workspaceId on each task or schedule"))
	h("POST /api/projects/{id}/merge", removedRoute("POST /api/project-groups/membership"))
	h("POST /api/projects/{id}/merge-dismissals", removedRoute("GET /api/project-groups"))
	h("POST /api/projects/{id}/split", removedRoute("POST /api/project-groups/membership"))
	agent("GET /api/projects/{id}/events", s.projectEvents)
	h("GET /api/workspaces/review", removedRoute("GET /api/project-groups"))
	agent("GET /api/harnesses", s.guardMachine(needManage, s.listHarnesses))
	agent("GET /api/harnesses/{kind}/status", s.guardMachine(needManage, s.harnessStatus))
	h("PUT /api/harnesses/{kind}/settings", s.guardMachine(needManage, s.harnessSettings))
	h("POST /api/harnesses/{kind}/actions/{action}", s.guardMachine(needManage, s.harnessAction))
	h("DELETE /api/harnesses/{kind}/connection", s.guardMachine(needManage, s.harnessDisconnect))
	// The same per machine (/api/harnesses is machine 1's).
	agent("GET /api/machines/{id}/harnesses", s.guardMachine(needManage, s.listHarnesses))
	agent("GET /api/machines/{id}/harnesses/{kind}/status", s.guardMachine(needManage, s.harnessStatus))
	h("PUT /api/machines/{id}/harnesses/{kind}/settings", s.guardMachine(needManage, s.harnessSettings))
	h("POST /api/machines/{id}/harnesses/{kind}/actions/{action}", s.guardMachine(needManage, s.harnessAction))
	h("DELETE /api/machines/{id}/harnesses/{kind}/connection", s.guardMachine(needManage, s.harnessDisconnect))
	agent("GET /api/machines", s.listMachines)
	agent("GET /api/capacity", s.getCapacity)
	h("GET /api/machines/removed", s.removedMachines)
	h("POST /api/machines/pairings", s.createPairing)
	// GET /api/machines/pairings/{id}, written so the mux can tell it from
	// GET /api/machines/{id}/harnesses (the more specific pattern below).
	h("GET /api/machines/{scope}/{id}", func(w http.ResponseWriter, r *http.Request) error {
		if r.PathValue("scope") != "pairings" {
			return fmt.Errorf("%w: %s", db.ErrNotFound, r.URL.Path)
		}
		return s.pairingStatus(w, r)
	})
	h("DELETE /api/machines/pairings/{id}", s.revokePairing)
	h("GET /api/machines/enrollment-keys", s.listEnrollmentKeys)
	h("POST /api/machines/enrollment-keys", s.createEnrollmentKey)
	h("DELETE /api/machines/enrollment-keys/{id}", s.revokeEnrollmentKey)
	agent("GET /api/machines/{id}", s.getMachine)
	h("PATCH /api/machines/{id}", s.guardMachine(needOwner, s.patchMachine))
	h("DELETE /api/machines/{id}", s.guardMachine(needOwner, s.removeMachine))
	h("POST /api/machines/{id}/ping", s.guardMachine(needManage, s.pingMachine))
	h("POST /api/machines/{id}/update", s.guardMachine(needOwner, s.updateMachine))
	h("POST /api/machines/{id}/skill", s.guardMachine(needOwner, s.changeMachineSkill))
	h("GET /api/instructions", s.forPerson(s.getInstructions))
	h("PUT /api/instructions", s.forPerson(s.saveInstructions))
	h("GET /api/machines/{id}/instructions", s.guardMachine(needOwner, s.forMachine(s.machineInstructions)))
	h("PATCH /api/machines/{id}/instructions", s.guardMachine(needOwner, s.forMachine(s.setMachineInstructions)))
	h("POST /api/machines/{id}/instructions/use", s.guardMachine(needOwner, s.forMachine(s.useInstructions)))
	h("GET /api/machines/{id}/instructions/files", s.guardMachine(needOwner, s.forMachine(s.instructionsFiles)))
	h("GET /api/skills", s.forPerson(s.listSkills))
	h("POST /api/skills", s.forPerson(s.addSkills))
	h("POST /api/skills/find", s.forPerson(s.findSkills))
	h("POST /api/skills/check", s.forPerson(s.checkSkills))
	h("GET /api/skills/{id}/changes", s.forPerson(s.reviewSkill))
	h("POST /api/skills/{id}/apply", s.forPerson(s.applySkill))
	h("DELETE /api/skills/{id}", s.forPerson(s.deleteSkill))
	h("GET /api/machines/{id}/skills", s.guardMachine(needOwner, s.forMachine(s.machineSkills)))
	h("PUT /api/machines/{id}/skills/{skill}", s.guardMachine(needOwner, s.forMachine(s.setMachineSkill(true))))
	h("DELETE /api/machines/{id}/skills/{skill}", s.guardMachine(needOwner, s.forMachine(s.setMachineSkill(false))))
	h("POST /api/machines/{id}/skills/{skill}/use", s.guardMachine(needOwner, s.forMachine(s.useSkill)))
	agent("GET /api/machines/{id}/load", s.guardMachine(needUse, s.machineLoad))
	agent("GET /api/machines/{id}/load/history", s.guardMachine(needUse, s.machineLoadHistory))
	h("GET /api/machines/{id}/sessions", s.guardMachine(needOwner, s.outsideSessions))
	// The registration owner's run list and stop (#900).
	agent("GET /api/machines/{id}/runs", s.listMachineRuns)
	agent("POST /api/machines/{id}/runs/{handle}/stop", s.stopMachineRun)
	mux.Handle("POST /api/worker/join", s.worker(false, true, false, s.joinWorker))
	mux.Handle("GET /api/worker/machine", s.worker(true, true, true, s.workerMachine))
	mux.Handle("POST /api/worker/consume", s.worker(true, true, false, s.workerConsume))
	mux.Handle("GET /api/worker/channel", s.worker(true, false, true, s.workerChannelStream))
	mux.Handle("POST /api/worker/channel", s.worker(true, false, true, s.workerChannelPost))
	mux.Handle("POST /api/worker/leave", s.worker(true, true, false, s.workerLeave))
	// The token's own machine's harness setup (`stage worker harness`, ADR 0034).
	mux.Handle("GET /api/worker/harnesses", s.worker(true, true, false, operator(s.listHarnesses)))
	mux.Handle("GET /api/worker/harnesses/{kind}/status", s.worker(true, true, false, operator(s.harnessStatus)))
	mux.Handle("PUT /api/worker/harnesses/{kind}/settings", s.worker(true, true, false, operator(s.harnessSettings)))
	mux.Handle("POST /api/worker/harnesses/{kind}/actions/{action}", s.worker(true, true, false, operator(s.harnessAction)))
	mux.Handle("DELETE /api/worker/harnesses/{kind}/connection", s.worker(true, true, false, operator(s.harnessDisconnect)))
	mux.Handle(GatewayPrefix+"/", s.worker(true, true, false, s.workerGateway))
	mux.Handle(WorkerPrefix, s.worker(true, true, false, func(w http.ResponseWriter, _ *http.Request) error {
		writeError(w, http.StatusNotFound, "not found")
		return nil
	}))
	agent("GET /api/connections", s.connections)
	agent("GET /api/connections/resolve", s.resolveConnection)
	agent("GET /api/connections/{connectionId}/capabilities", s.guardConnection(needUse, "connectionId", s.executionCapabilities))
	h("PUT /api/connections/{connectionId}/auto-complete", s.guardConnection(needManage, "connectionId", s.setAutoComplete))
	h("PUT /api/connections/{connectionId}/new-task-config", s.guardConnection(needManage, "connectionId", s.setNewTaskConfig))
	h("GET /api/connections/{connectionId}/facts", s.guardConnection(needManage, "connectionId", s.connectionFacts))
	h("DELETE /api/connections/{connectionId}", s.guardConnection(needOwner, "connectionId", s.forgetConnection))
	agent("POST /api/connections/{connectionId}/observations", s.guardConnection(needUse, "connectionId", s.pushObservations))
	h("POST /api/tasks/{id}/launch-link/preview", s.previewLaunchLink)
	h("POST /api/tasks/{id}/launch-link", s.attachLaunchLink)
	h("GET /api/connections/{connectionId}/projects", removedRoute("GET /api/connections/{connectionId}/workspaces"))
	h("GET /api/connections/{connectionId}/workspaces", s.guardConnection(needUse, "connectionId", s.workspaces))
	agent("POST /api/connections/{connectionId}/workspaces", s.guardConnection(needManage, "connectionId", s.addWorkspace))
	h("GET /api/connections/{connectionId}/directories", s.guardConnection(needManage, "connectionId", s.browseDirectories))
	h("POST /api/connections/{connectionId}/resolve", removedRoute("POST /api/sync and GET /api/connections/{connectionId}/workspaces"))
	h("POST /api/connections/{connectionId}/workspaces/decline", removedRoute("POST /api/project-groups/membership"))
	h("POST /api/connections/{connectionId}/workspaces/undecline", removedRoute("POST /api/project-groups/membership"))

	for target, path := range map[execution.ActionTarget]string{
		execution.TargetConnection: "/api/connections/{id}/actions",
		execution.TargetSession:    "/api/tasks/{id}/actions",
		execution.TargetProject:    "/api/projects/{id}/actions",
	} {
		handle := func(w http.ResponseWriter, r *http.Request) error {
			return s.actions(w, r, target)
		}
		if target == execution.TargetConnection {
			handle = s.guardConnection(needManage, "id", handle)
		}
		agent("GET "+path, handle)
		agent("POST "+path+"/{action}", handle)
	}

	agent("GET /api/tasks", s.listTasks)
	agent("POST /api/tasks", s.createTask)
	agent("GET /api/tasks/ready", s.readyTasks)
	agent("POST /api/tasks/claim-next", s.claimNext)
	agent("GET /api/tasks/{id}", s.getTask)
	h("GET /api/tasks/{id}/completion-preview", s.completionPreview)
	h("POST /api/tasks/{id}/complete", s.completeTask)
	agent("POST /api/tasks/{id}/reopen", s.reopenTask)
	agent("POST /api/tasks/{id}/close", s.closeTask)
	agent("PATCH /api/tasks/{id}", s.updateTask)
	agent("DELETE /api/tasks/{id}", s.deleteTask)
	agent("POST /api/tasks/{id}/start", s.startTask)
	agent("POST /api/tasks/{id}/resume-automation", s.resumeAutomation(db.WorkTask))
	agent("POST /api/tasks/{id}/stop", s.stopTask)
	agent("POST /api/tasks/{id}/pause", s.pauseTask)
	agent("POST /api/tasks/{id}/resume", s.resumeTask)
	agent("POST /api/tasks/{id}/claim", s.claimTask)
	agent("POST /api/tasks/{id}/claim/sessions", s.attachSession)
	agent("POST /api/tasks/{id}/report", s.reportTask)
	agent("POST /api/tasks/{id}/notify", s.notifyUser)
	agent("POST /api/tasks/{id}/release", s.releaseTask)
	agent("PATCH /api/tasks/{id}/work", s.setWorkDetails)
	agent("POST /api/tasks/{id}/discard-run", s.discardRun)
	agent("GET /api/tasks/{id}/requests", s.taskRequests)
	agent("GET /api/tasks/{id}/queue", s.taskQueue)
	h("DELETE /api/tasks/{id}/queue/{qid}", s.changeTaskQueue(false))
	h("POST /api/tasks/{id}/queue/{qid}/steer", s.changeTaskQueue(true))
	h("PATCH /api/tasks/{id}/queue/{qid}", s.editTaskQueue)
	h("POST /api/tasks/{id}/queue/{qid}/move", s.moveTaskQueue)
	agent("GET /api/tasks/{id}/activity", s.taskActivity)
	agent("GET /api/tasks/{id}/sessions/{attempt}", s.getTaskSession)
	h("POST /api/tasks/{id}/requests/{rid}", s.respondRequest)
	h("POST /api/tasks/{id}/messages", s.sendMessage)
	agent("POST /api/tasks/{id}/duplicate", s.duplicateTask)
	agent("POST /api/tasks/{id}/archive", s.archiveTask)
	agent("POST /api/tasks/{id}/unarchive", s.unarchiveTask)
	agent("PUT /api/tasks/{id}/needs", s.setNeeds)
	agent("GET /api/tasks/{id}/journal", s.taskJournal)
	agent("POST /api/tasks/{id}/journal", s.taskJournal)

	agent("GET /api/trees", s.listTrees)
	agent("POST /api/trees", s.createTree)
	agent("GET /api/trees/{id}", s.getTree)
	agent("PATCH /api/trees/{id}", s.updateTree)
	agent("DELETE /api/trees/{id}", s.deleteTree)
	agent("POST /api/trees/{id}/dissolve", s.dissolveTree)
	agent("POST /api/trees/{id}/complete", s.completeTree)
	agent("POST /api/trees/{id}/close", s.closeTree)
	agent("POST /api/trees/{id}/reopen", s.reopenTree)
	agent("POST /api/trees/{id}/archive", s.archiveTree)
	agent("POST /api/trees/{id}/unarchive", s.unarchiveTree)
	agent("POST /api/trees/{id}/tasks", s.addToTree)
	agent("DELETE /api/trees/{id}/tasks/{taskId}", s.removeFromTree)
	agent("POST /api/trees/{id}/start", s.startTree)
	agent("POST /api/trees/{id}/pause", s.pauseTree)
	agent("POST /api/trees/{id}/resume", s.resumeTree)
	agent("POST /api/trees/{id}/target", s.setTreeTarget)
	agent("GET /api/trees/{id}/journal", s.treeJournal)
	agent("POST /api/trees/{id}/journal", s.treeJournal)
	agent("GET /api/journal/{id}", s.getJournalEntry)

	agent("GET /api/schedules", s.listSchedules)
	agent("POST /api/schedules", s.createSchedule)
	agent("POST /api/schedules/preview", s.previewSchedule)
	agent("GET /api/schedules/{id}", s.getSchedule)
	agent("PATCH /api/schedules/{id}", s.updateSchedule)
	agent("DELETE /api/schedules/{id}", s.deleteSchedule)
	agent("POST /api/schedules/{id}/run", s.runSchedule)
	agent("POST /api/schedules/{id}/resume-automation", s.resumeAutomation(db.WorkSchedule))

	agent("POST /api/uploads", s.uploadImage)
	agent("GET /api/attachments/{id}", s.getAttachment)
	agent("DELETE /api/attachments/{id}", s.deleteAttachment)

	agent("GET /api/connections/{connectionId}/sessions/{id}/context", s.sessionContext)

	agent("GET /api/snippets", s.listSnippets)
	agent("POST /api/snippets", s.createSnippet)
	agent("GET /api/snippets/{id}", s.getSnippet)
	agent("PATCH /api/snippets/{id}", s.updateSnippet)
	agent("DELETE /api/snippets/{id}", s.deleteSnippet)

	agent("GET /api/notes", s.listNotes)
	agent("POST /api/notes", s.createNote)
	agent("GET /api/notes/{id}", s.getNote)
	agent("PATCH /api/notes/{id}", s.updateNote)
	agent("DELETE /api/notes/{id}", s.deleteNote)
	agent("POST /api/notes/{id}/tick", s.tickNote)

	agent("GET /api/stats", s.getStats)
	agent("GET /api/stats/pull-requests", s.listStatsPullRequests)

	agent("GET /api/refs/resolve", s.resolveRef)

	agent("GET /api/preferences", s.getPreferences)
	h("PUT /api/preferences/default-connection", s.putDefaultConnection)
	h("PUT /api/preferences/notifications", s.putNotifyEvents)
	h("GET /api/appearance/icon", s.getAppIcon)
	admin("PUT /api/appearance/icon", s.putAppIcon)
	admin("PUT /api/appearance/name", s.putAppName)

	h("GET /api/push/config", s.pushConfig)
	h("POST /api/push/subscriptions", s.subscribePush)
	h("DELETE /api/push/subscriptions", s.unsubscribePush)
	passive("POST /api/push/subscriptions/check", s.checkPush)
	passive("POST /api/push/delivery", s.pushDelivery)
	h("POST /api/push/test", s.testPush)
	passive("POST /api/presence", s.presence)
	h("GET /api/badge", s.badge)
	h("GET /api/notifications", s.listNotifications)
	h("GET /api/notifications/groups", s.listNotificationGroups)
	h("POST /api/notifications/read", s.readNotifications)
	passive("GET /api/notifications/unread-tags", s.unreadNotificationTags)
	passive("GET /api/notifications/stream", s.streamNotifications)

	mux.HandleFunc("/api/", s.authorizeRoute("/api/", humanRoute, routeTeam{class: teamNone}, func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	}))
	// Every response names the API contract version; clients refuse a
	// server whose version differs from theirs.
	apiVersion := strconv.Itoa(buildinfo.APIVersion)
	return s, RejectMachineTokens(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(buildinfo.APIVersionHeader, apiVersion)
		mux.ServeHTTP(w, r)
	}))
}

// treeChanged notifies OnTreeChange.
func (s *server) treeChanged() {
	if s.OnTreeChange != nil {
		s.OnTreeChange()
	}
}

// Health is GET /api/health: whether this is a live Stage server with a
// working database, which build it is, and (separately) each connected
// harness's last known state. A harness being offline does not make the
// server unhealthy.
type Health struct {
	Status     string `json:"status"` // ok | error (database unreachable)
	DB         string `json:"db"`     // ok | error
	Service    string `json:"service"`
	Identity   string `json:"identity"`
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	APIVersion int    `json:"apiVersion"`
	InstanceID string `json:"instanceId"`
	// CLI is the Stage CLI on this server machine's PATH (stage, stage-dev
	// or the install's --cli-name).
	CLI       string     `json:"cli"`
	StartedAt *time.Time `json:"startedAt"`
	// Schema is the database's migration version (0 when unreachable).
	Schema int64 `json:"schema"`
	// Engine is the storage engine: sqlite | postgres (never its URL).
	Engine string `json:"engine"`
	// PublicURL is STAGE_PUBLIC_URL, null when unset: the address copied
	// Stage links use on hosts whose own origin is not shareable (desktop).
	PublicURL *string `json:"publicUrl"`
	// Harnesses is each connector's memory-only summary, in registry order.
	Harnesses    []HealthHarness `json:"harnesses"`
	SharedAccess bool            `json:"sharedAccess,omitempty"`
}

// HealthHarness is one connected harness in Health.
type HealthHarness struct {
	Kind         string  `json:"kind"`
	ConnectionID int64   `json:"connectionId"`
	Configured   bool    `json:"configured"`
	Connected    bool    `json:"connected"`
	LastError    *string `json:"lastError"`
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	h := Health{
		Status: "ok", DB: "ok", Service: buildinfo.Service, Identity: buildinfo.Identity,
		Version: buildinfo.Version, Commit: buildinfo.Revision(), APIVersion: buildinfo.APIVersion,
		InstanceID: s.Instance.InstanceID, CLI: s.cliName(), Engine: s.Config.Database.Engine(), SharedAccess: s.Access != nil,
	}
	if !s.Instance.StartedAt.IsZero() {
		t := s.Instance.StartedAt
		h.StartedAt = &t
	}
	if u := s.publicURL(); u != "" {
		h.PublicURL = &u
	}
	h.Harnesses = []HealthHarness{}
	// The harness setup API serves the local machine's connectors.
	s.connectors().Each(func(machine int64, d harness.Descriptor, c harness.Connector) {
		if machine != s.Engine.Connections.Machines().DefaultID() {
			return
		}
		sum := c.Summary(r.Context())
		if sum.LastError == "" {
			if saved, err := s.Store.HarnessSyncStatus(r.Context(), machine, d.Kind); err == nil && saved.LastError != nil {
				sum.LastError = *saved.LastError
			}
		}
		sum = s.harnessSummary(sum)
		hh := HealthHarness{Kind: d.Kind, ConnectionID: sum.ConnectionID, Configured: sum.Configured, Connected: sum.Connected}
		if sum.LastError != "" {
			hh.LastError = &sum.LastError
		}
		h.Harnesses = append(h.Harnesses, hh)
	})
	status := http.StatusOK
	if v, err := s.Store.SchemaVersion(r.Context()); err != nil {
		h.Status, h.DB, status = "error", "error", http.StatusServiceUnavailable
	} else {
		h.Schema = v
	}
	writeJSON(w, status, h)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

// writeError writes the contract error shape {"error": msg}.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func removedRoute(replacement string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, _ *http.Request) error {
		writeJSON(w, http.StatusGone, map[string]string{
			"code": "removed", "error": "Removed. Use " + replacement + ".",
		})
		return nil
	}
}

// writeErr maps app errors to contract statuses.
func (s *server) writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var (
		invalid    *db.InvalidError
		conflict   *db.ConflictError
		harnessErr *db.HarnessError
		pushErr    *notify.PushError
		changed    *db.PreviewChangedError
	)
	if writeAuthErr(w, err) {
		return
	}
	var unavailable *remote.UnavailableError
	var uncertain *execution.ActionUncertain
	var outcome *execution.OutcomeUncertain
	var notListed *workspaceNotListed
	var forbidden actionForbidden
	var self selfForbidden
	var answered *db.AlreadyAnsweredError
	var held *db.ClaimHeldError
	var denied *db.ForbiddenError
	var gone *db.UnavailableError
	var limited *db.RateLimitedError
	switch {
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limited.RetryAfter.Seconds()))))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": limited.Msg, "code": "rate_limited"})
	case errors.As(err, &denied):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": denied.Msg, "code": denied.Code})
	case errors.As(err, &held):
		holder := db.Task{State: held.State, AgentRun: new(held.Holder)}
		holder.MarkClaimStale(s.claimStaleAfter(), time.Now())
		writeJSON(w, http.StatusConflict, map[string]any{"error": held.Error(), "code": "claim_held", "holder": holder.AgentRun})
	case errors.As(err, &answered):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": answered.Error(), "code": "already_answered", "state": answered.State, "stateRevision": answered.StateRevision,
		})
	case errors.As(err, &outcome):
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": outcome.Error(), "code": "outcome_uncertain"})
	case errors.As(err, &notListed):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": notListed.Error(), "code": "workspace_not_listed"})
	case errors.As(err, &forbidden):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error(), "code": "action_forbidden"})
	case errors.As(err, &self):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": self.msg, "code": "self_action_forbidden"})
	case errors.As(err, &uncertain):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": uncertain.Error(), "code": "action_outcome_unknown"})
	case errors.As(err, &unavailable):
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": unavailable.Message, "code": unavailable.Code})
	case errors.Is(err, execution.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "Harness unavailable")
	case errors.As(err, &invalid) && invalid.Code != "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": invalid.Msg, "code": invalid.Code})
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, invalid.Msg)
	case errors.As(err, &gone):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": gone.Msg, "code": gone.Code})
	case errors.Is(err, coordinator.ErrStopFailed):
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": coordinator.ErrStopFailed.Error(), "code": "stop_failed"})
	case errors.Is(err, db.ErrNoTeamScope):
		// The request's membership ended after it was admitted.
		writeTeamError(w, auth.ErrTeamForbidden)
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &changed):
		writeJSON(w, http.StatusConflict, map[string]any{
			"code": "preview_changed", "error": changed.Error(), "preview": changed.Fresh,
		})
	case errors.As(err, &conflict) && conflict.Code != "":
		writeJSON(w, http.StatusConflict, map[string]string{"error": conflict.Msg, "code": conflict.Code})
	case errors.As(err, &conflict):
		writeError(w, http.StatusConflict, conflict.Msg)
	case errors.As(err, &harnessErr):
		writeError(w, http.StatusBadGateway, harnessErr.Error())
	case errors.As(err, &pushErr):
		writeError(w, http.StatusBadGateway, pushErr.Msg)
	default:
		s.log.Error("api error", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
