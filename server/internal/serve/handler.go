package serve

import (
	"context"
	"net"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/appicon"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/webui"
)

// agentListenerKey marks requests that arrived on the private agent socket.
type agentListenerKey struct{}

// newHandler is the one handler set every listener serves: the API, MCP, the
// app icon files and the web UI.
func newHandler(o Options, h *host, a *accessMode, rt *workRuntime) http.Handler {
	mux := http.NewServeMux()
	// The MCP handler serves through the API router, and the router's agent
	// gateway route serves MCP: bound once both exist, before serving.
	var mcpHandler http.Handler
	// Transcript pollers and their event streams end with ctx, so Shutdown
	// does not wait on open streams.
	apiHandler := api.NewRouter(api.Deps{
		Config: h.cfg, Store: rt.store, Engine: rt.eng, Push: rt.notifier, Logger: h.logger,
		Inbox: rt.inbox, Instance: h.meta, OnTreeChange: rt.kickTrees,
		Secrets: rt.secrets, Elevated: rt.elevated, Access: a.api, InstallationID: a.state.ID,
		LiveConnectors: rt.connectors,
		Harnesses:      rt.registry, Channels: rt.channels, Load: rt.load, Machines: rt.hosts, Updates: api.NewUpdates(rt.store, rt.channels, o.UpdateMain, updateSource(o.UpdateSource), rt.notifier.Record, h.logger),
		Skill: rt.skill, Packages: rt.packages.List, Instructions: rt.instructions, Skills: rt.skills,
		MCP: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mcpHandler.ServeHTTP(w, r) }),
	})
	mcpHandler = a.api.MCP(agenttools.HTTPHandler(&capability.API{
		Client: client.NewInProcess(apiHandler, h.addrs[0].URL()), CLI: rt.cliName,
	}))
	// Browser-facing endpoints get the request-origin policy; the UI's
	// static files do not need it.
	mux.Handle("/api/", a.policy.Wrap(apiHandler))
	// Streamable HTTP MCP: the agent tools over this server's own REST API,
	// served in-process (no dial back to a listener, tcp or unix), so
	// validation stays in one place. No local file access.
	// Machine tokens are worker-route credentials only (api.RejectMachineTokens;
	// /api applies it itself).
	mux.Handle("/mcp", a.policy.Wrap(mcpHandler))
	// The app icon files and manifest are drawn from this server's icon
	// choice (DESIGN.md "Brand mark"), ahead of the embedded UI's copies.
	// Public like the UI: browsers fetch them without credentials.
	loadIcon := api.LoadAppIcon(rt.store, api.DevServer(h.cfg))
	icons := appicon.Handler(loadIcon)
	for _, p := range appicon.Paths {
		mux.Handle(p, icons)
	}
	mux.Handle("/", webui.Handler(loadIcon))

	if a.localAgent == nil {
		return mux
	}
	agent := a.api.LocalAgent(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, local := r.Context().Value(agentListenerKey{}).(struct{}); local {
			agent.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// listenerContext is the base context of l's requests: base, marked when l is
// the private agent socket.
func (a *accessMode) listenerContext(base context.Context, l net.Listener) context.Context {
	if a.localAgent != nil && l == a.localAgent {
		return context.WithValue(base, agentListenerKey{}, struct{}{})
	}
	return base
}
