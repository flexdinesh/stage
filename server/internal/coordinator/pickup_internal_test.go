package coordinator

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// pickupLine names the next step an agent may take from each state, with
// the installed CLI name (the blocked case reads needs from the store and
// is covered by the API test).
func TestPickupLine(t *testing.T) {
	s := &Service{}
	id, tree := int64(7), int64(3)
	acc := int64(1)
	title := "Fix login"
	closed := db.TreeClosed
	ready := db.ReadinessReady
	for _, c := range []struct {
		name string
		task db.Task
		want []string
	}{
		{"completed", db.Task{State: db.StateDone, AcceptanceID: &acc}, []string{"is completed in Stage", "stage-dev task reopen 7"}},
		{"held", db.Task{State: db.StateRunning, AgentRun: &db.AgentRun{Active: true, Actor: "agent", SessionTitle: &title, Stale: true}}, []string{`claimed by an agent in session "Fix login"`, "The claim is stale", "stage-dev task release 7"}},
		{"done", db.Task{State: db.StateDone}, []string{"waits for review", "stage-dev task complete 7 --summary TEXT"}},
		{"failed", db.Task{State: db.StateFailed}, []string{"is failed. Claim it", "stage-dev task claim 7", "takes over its attempt"}},
		{"running", db.Task{State: db.StateRunning}, []string{"in a session Stage launched", "Stage stops following it"}},
		{"launching", db.Task{State: db.StateLaunching}, []string{"is launching"}},
		{"closed tree", db.Task{State: db.StateBacklog, TreeID: &tree, TreeStatus: &closed}, []string{"in a closed tree"}},
		{"tree run by stage", db.Task{State: db.StateBacklog, TreeID: &tree, RunBy: db.RunByStage}, []string{"Tree #3 is run by Stage", "stage-dev tree edit 3 --run-by agent", "stage-dev task claim 7"}},
		{"standalone run by stage", db.Task{State: db.StateBacklog, RunBy: db.RunByStage}, []string{"run by Stage and not claimed", `update_task {id: 7, runBy: "agent"}`, "stage-dev task edit 7 --run-by agent"}},
		{"ready", db.Task{State: db.StateBacklog, RunBy: db.RunByAgent, Readiness: &ready}, []string{"is ready and not claimed", "stage-dev task claim 7"}},
	} {
		c.task.ID = id
		got, err := s.pickupLine(t.Context(), c.task, "stage-dev")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Fatalf("%s: %q lacks %q", c.name, got, want)
			}
		}
	}
}
