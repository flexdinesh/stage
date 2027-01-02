package api_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/api"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/packages"
)

// Whoever may use the machine reads its packages. A grant on one of its
// connections is not enough, and an agent is refused whoever it works for.
func TestMachinePackagesAccess(t *testing.T) {
	re := newRunsEnv(t)
	d := *re.deps
	d.Packages = func(context.Context) []packages.Status {
		return []packages.Status{{ID: "gh", State: packages.Ready}}
	}
	re.h = api.NewRouter(d)
	path := fmt.Sprintf("/api/machines/%d/packages", db.LocalMachine)
	for who, cookie := range map[string]string{"owner": re.alice, "grantee": re.bob} {
		var got struct{ Packages []packages.Status }
		re.do(t, call{method: "GET", path: path, cookie: cookie}, 200, &got)
		if len(got.Packages) != 1 || got.Packages[0].State != packages.Ready {
			t.Errorf("%s: %+v", who, got)
		}
	}
	for who, cookie := range map[string]string{"team admin": re.owner, "member": re.carol, "connection grantee": re.dan} {
		t.Run(who, func(t *testing.T) { re.do(t, call{method: "GET", path: path, cookie: cookie}, 404, nil) })
	}
	agent := call{method: "GET", path: path, bearer: re.agentCredential(t, re.alice, re.def)}
	re.code(t, agent, 403, "principal_forbidden")
	// Someone else's machine, and one that is not connected.
	other := fmt.Sprintf("/api/machines/%d/packages", re.machine)
	re.do(t, call{method: "GET", path: other, cookie: re.bob}, 404, nil)
	re.code(t, call{method: "GET", path: other, cookie: re.alice}, 409, "machine_offline")
}
