package bridge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flexdinesh/stage/desktop/app/session"
)

// TestTeamDenial: in a Teams v1 view, scoped routes need exactly one
// current view generation and exactly one selector naming the view's team;
// account, bootstrap and team administration routes pass without either.
func TestTeamDenial(t *testing.T) {
	v := session.View{Generation: 7, Teams: true, Team: 4, Ctx: context.Background()}
	none := session.View{Generation: 8, Teams: true, Ctx: context.Background()}
	cases := []struct {
		name       string
		view       session.View
		target     string
		header     map[string][]string
		attachment bool
		code       string
	}{
		{"scoped", v, "/api/tasks/1", map[string][]string{"Stage-View": {"7"}, "Stage-Team-Id": {"4"}}, false, ""},
		{"stream query", v, "/api/notifications/stream?teamId=4&stage-view=7", nil, false, ""},
		{"attachment scope carries the view", v, "/api/attachments/3?teamId=4", nil, true, ""},
		{"missing view", v, "/api/tasks/1", map[string][]string{"Stage-Team-Id": {"4"}}, false, "view_changed"},
		{"stale view", v, "/api/tasks/1", map[string][]string{"Stage-View": {"6"}, "Stage-Team-Id": {"4"}}, false, "view_changed"},
		{"duplicate view", v, "/api/tasks/1?stage-view=7", map[string][]string{"Stage-View": {"7"}, "Stage-Team-Id": {"4"}}, false, "view_changed"},
		{"missing team", v, "/api/tasks/1", map[string][]string{"Stage-View": {"7"}}, false, "invalid_team"},
		{"duplicate team", v, "/api/tasks/1?teamId=4", map[string][]string{"Stage-View": {"7"}, "Stage-Team-Id": {"4"}}, false, "invalid_team"},
		{"another team", v, "/api/tasks/1", map[string][]string{"Stage-View": {"7"}, "Stage-Team-Id": {"5"}}, false, "view_changed"},
		{"attachment of another team", v, "/api/attachments/3?teamId=5", nil, true, "view_changed"},
		{"chooser refuses work", none, "/api/tasks/1", map[string][]string{"Stage-View": {"8"}, "Stage-Team-Id": {"4"}}, false, "team_required"},
		{"account route", v, "/api/me", nil, false, ""},
		{"team list", none, "/api/teams", nil, false, ""},
		{"team check", none, "/api/teams/9", nil, false, ""},
		{"team admin", v, "/api/admin/teams/9/first-admin-invitations", nil, false, ""},
		{"auth", v, "/api/auth/status", nil, false, ""},
		{"presence", v, "/api/presence", nil, false, ""},
		{"health", none, "/api/health", nil, false, ""},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "mygo://localhost"+c.target, nil)
		for k, vals := range c.header {
			r.Header[k] = vals
		}
		d := teamDenial(r, c.view, c.attachment)
		got := ""
		if d != nil {
			got = d.code
		}
		if got != c.code {
			t.Errorf("%s: refusal %q, want %q", c.name, got, c.code)
		}
	}
}
