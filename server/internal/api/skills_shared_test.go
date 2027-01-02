package api_test

import (
	"fmt"
	"testing"
)

// Each person has their own shared skills, and only a machine's owner puts them
// there: not its team's admin, not a member it is shared with, and no agent.
func TestSkillsOwnership(t *testing.T) {
	re := newRegistrationsEnv(t)
	_, code := re.pair(t, re.alice, re.red, "")
	machine := re.join(t, code, "", 201).MachineID
	own := fmt.Sprintf("/api/machines/%d/skills", machine)
	in := teamOf(re.red)
	re.do(t, call{method: "PUT", path: fmt.Sprintf("/api/machines/%d/grants", machine), body: `{"subject":{"kind":"team"}}`, cookie: re.alice, headers: [][2]string{in}}, 201, nil)
	re.do(t, call{method: "GET", path: own, cookie: re.alice, headers: [][2]string{in}}, 200, nil)
	onMachine := [][3]string{{"GET", own, ""}, {"PUT", own + "/1", "{}"}, {"DELETE", own + "/1", ""}, {"POST", own + "/1/use", `{"agent":"claude"}`}}
	for _, r := range onMachine {
		for who, cookie := range map[string]string{"admin": re.owner, "member": re.bob} {
			if code := re.do(t, call{method: r[0], path: r[1], body: r[2], cookie: cookie, headers: [][2]string{in}}, 403, nil)["code"]; code != "resource_forbidden" {
				t.Fatalf("%s %v: %v", who, r, code)
			}
		}
	}
	bearer := re.agentCredential(t, re.alice, re.red)
	for _, r := range append(onMachine, [][3]string{{"GET", "/api/skills", ""}, {"POST", "/api/skills", "{}"}, {"POST", "/api/skills/find", "{}"}, {"POST", "/api/skills/check", "{}"},
		{"GET", "/api/skills/1/changes", ""}, {"POST", "/api/skills/1/apply", "{}"}, {"DELETE", "/api/skills/1", ""}}...) {
		re.do(t, call{method: r[0], path: r[1], body: r[2], bearer: bearer}, 403, nil)
	}
}
