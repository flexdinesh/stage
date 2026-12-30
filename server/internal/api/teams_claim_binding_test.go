package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
)

// Teams v1 (#902) through the router: a claim belongs to the verified
// account and team behind it. Dan's agent sending Carol's exact caller
// session hint is refused with a 409 that names none of Carol's sessions
// or reporters; Carol's agent keeps owning the claim; Dan's agent may
// still report it (reports stay open to every viewer).
func TestTeamsClaimBindsAccount(t *testing.T) {
	se := newStartEnv(t)
	credential := func(cookie string) string {
		var cred struct{ Token string }
		se.do(t, call{method: "POST", path: "/api/account/agent-credential", body: fmt.Sprintf(`{"teamId":%d}`, se.def), cookie: cookie}, 200, &cred)
		return cred.Token
	}
	carol, dan := credential(se.carol), credential(se.dan)
	hint := "shared-hint-902"
	agent := func(token, path, body string) call {
		return call{method: "POST", path: path, body: body, bearer: token, headers: [][2]string{{agentctx.CallerHeader, "1:" + hint}}}
	}
	id := se.task(t, se.alice, dbtest.T3Connection, se.ws, `,"runBy":"agent"`)
	claim := fmt.Sprintf("/api/tasks/%d/claim", id)
	se.do(t, agent(carol, claim, `{"reporter":{"label":"carol-bot"}}`), 201, nil)

	for _, body := range []string{"", `{"exclusive":false}`} {
		res := se.do(t, agent(dan, claim, body), 409, nil)
		if res["code"] != "claim_held" {
			t.Fatalf("dan's claim = %v", res)
		}
		holder, _ := res["holder"].(map[string]any)
		if holder == nil || holder["session"] != nil || holder["reporter"] != nil || holder["sessions"] != nil {
			t.Fatalf("holder disclosed: %v", holder)
		}
		if msg, _ := res["error"].(string); strings.Contains(msg, hint) || strings.Contains(msg, "carol-bot") {
			t.Fatalf("refusal discloses the holder: %s", msg)
		}
	}
	// Carol's agent still owns it: no new claim.
	se.do(t, agent(carol, claim, ""), 200, nil)
	// Dan's agent reports it: allowed, and not as the claimant.
	se.do(t, agent(dan, fmt.Sprintf("/api/tasks/%d/report", id), `{"state":"completed","summary":"done by dan","requestId":"r-dan-902"}`), 200, nil)
	detail := se.do(t, call{method: "GET", path: fmt.Sprintf("/api/tasks/%d", id), cookie: se.alice}, 200, nil)
	if strings.Contains(fmt.Sprint(detail["acceptances"]), "carol-bot") {
		t.Fatalf("dan's report recorded carol's reporter: %v", detail["acceptances"])
	}
}
