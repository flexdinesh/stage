package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// On a shared server an agent's message follows its task: a private task's
// reaches its owner alone, and another member's agent cannot name that task.
func TestTeamsNotifyPrivateTask(t *testing.T) {
	le := newLiveNotifyEnv(t)
	credential := func(cookie string) string {
		var cred struct{ Token string }
		le.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, le.def), cookie: cookie}, 200, &cred)
		return cred.Token
	}
	const sentinel = "sentinel-message-5d1e"
	notify := func(cookie string, id int64, text, request string) call {
		return call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/notify", id), bearer: credential(cookie),
			body: fmt.Sprintf(`{"text":%q,"requestId":%q}`, text, request), headers: [][2]string{{agentctx.CallerHeader, "1:shared-hint"}}}
	}
	claim := func(cookie, extra string) int64 {
		id := le.task(t, le.alice, dbtest.T3Connection, le.ws, `,"runBy":"agent"`+extra)
		le.do(t, call{method: "POST", path: fmt.Sprintf("/api/tasks/%d/claim", id), bearer: credential(cookie), headers: [][2]string{{agentctx.CallerHeader, "1:shared-hint"}}}, 201, nil)
		return id
	}
	private := claim(le.alice, `,"visibility":"private"`)
	le.do(t, notify(le.dan, private, "Hi", "n-1"), 404, nil)
	le.do(t, notify(le.alice, private, sentinel, "n-1"), 200, nil)
	for _, who := range []struct{ name, cookie string }{{"dan", le.dan}, {"admin", le.owner}} {
		le.noSentinel(t, who.name, who.cookie, sentinel)
	}
	if rows, _ := le.stream(t, le.alice); len(rows) != 1 || rows[0].Body != sentinel {
		t.Fatalf("the owner's stream %+v", rows)
	}

	// The same session hint on a team task: another account is not its holder.
	team := claim(le.alice, "")
	le.do(t, notify(le.dan, team, "Hi", "n-1"), 409, nil)
	le.do(t, notify(le.alice, team, "Staging is up.", "n-1"), 200, nil)
	if rows, _ := le.stream(t, le.dan); len(rows) != 1 || !strings.Contains(rows[0].Body, "Staging") {
		t.Fatalf("a member's stream %+v", rows)
	}
}
