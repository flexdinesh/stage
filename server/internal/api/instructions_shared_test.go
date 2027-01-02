package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/instructions"
)

// Each person has their own shared instructions, and only a machine's owner
// uses them there: not its team's admin, not a member it is shared with, and no
// agent.
func TestInstructionsOwnership(t *testing.T) {
	re := newRegistrationsEnv(t)
	_, code := re.pair(t, re.alice, re.red, "")
	machine := re.join(t, code, "", 201).MachineID
	own := fmt.Sprintf("/api/machines/%d/instructions", machine)
	in := teamOf(re.red)
	at := func(cookie, method, path, body string) call {
		return call{method: method, path: path, body: body, cookie: cookie, headers: [][2]string{in}}
	}
	type text struct {
		Text     string
		Machines []instructions.Machine
	}
	var got text
	re.do(t, call{method: "PUT", path: "/api/instructions", body: `{"text":"alice's","revision":0}`, cookie: re.alice}, 200, nil)
	if re.do(t, call{method: "GET", path: "/api/instructions", cookie: re.bob}, 200, &got); got.Text != "" {
		t.Fatalf("bob reads %q", got.Text)
	}
	re.do(t, at(re.alice, "PUT", fmt.Sprintf("/api/machines/%d/grants", machine), `{"subject":{"kind":"team"}}`), 201, nil)
	var m instructions.Machine
	if re.do(t, at(re.alice, "PATCH", own, `{"on":true}`), 200, &m); !m.On || m.Status != instructions.StatusOffline {
		t.Fatalf("on: %+v", m)
	}
	for _, r := range [][3]string{{"GET", own, ""}, {"PATCH", own, `{"on":false}`}, {"POST", own + "/use", `{"agent":"claude"}`}, {"GET", own + "/files", ""}} {
		for who, cookie := range map[string]string{"admin": re.owner, "member": re.bob} {
			if code := re.do(t, at(cookie, r[0], r[1], r[2]), 403, nil)["code"]; code != "resource_forbidden" {
				t.Fatalf("%s %v: %v", who, r, code)
			}
		}
	}
	// Another person's save leaves Alice's machine alone.
	if re.do(t, call{method: "PUT", path: "/api/instructions", body: `{"text":"bob's","revision":0}`, cookie: re.bob}, 200, &got); len(got.Machines) != 0 {
		t.Fatalf("bob's save reached %+v", got.Machines)
	}
	if re.do(t, call{method: "PUT", path: "/api/instructions", body: `{"text":"alice's, again","revision":1}`, cookie: re.alice}, 200, &got); len(got.Machines) != 1 || got.Machines[0].MachineID != machine {
		t.Fatalf("alice's save reached %+v", got.Machines)
	}
	for cookie, want := range map[string]int{re.alice: 1, re.bob: 0} {
		if re.do(t, call{method: "GET", path: "/api/instructions", cookie: cookie}, 200, &got); len(got.Machines) != want {
			t.Fatalf("used by %+v, want %d", got.Machines, want)
		}
	}
	bearer := re.agentCredential(t, re.alice, re.red)
	for _, r := range [][3]string{{"GET", "/api/instructions", ""}, {"PUT", "/api/instructions", `{"text":"x","revision":2}`}, {"GET", own, ""}, {"PATCH", own, `{"on":false}`}} {
		re.do(t, call{method: r[0], path: r[1], body: r[2], bearer: bearer}, 403, nil)
	}
}
