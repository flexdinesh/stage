package api

import "time"

// SetStreamPing overrides the event stream ping interval; the returned func restores it.
func SetStreamPing(d time.Duration) func() {
	old := streamPing
	streamPing = d
	return func() { streamPing = old }
}

// WorkerInstall is workerInstall: the pinned worker install command.
var WorkerInstall = workerInstall

// RouteTeams is each authorized pattern's audience and team class, as
// "audience/class" with a "+converted" suffix for converted routes.
func RouteTeams(deps Deps) map[string]string {
	s, _ := newRouter(deps)
	out := make(map[string]string, len(s.routes))
	for p, r := range s.routes {
		v := [...]string{"human", "agent", "admin", "passive"}[r.audience] + "/" + r.team.class.String()
		if r.team.converted {
			v += "+converted"
		}
		out[p] = v
	}
	return out
}
