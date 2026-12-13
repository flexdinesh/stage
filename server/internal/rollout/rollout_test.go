package rollout_test

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/rollout"
)

func TestTeamsZeroValueIsLegacy(t *testing.T) {
	var legacy rollout.Teams
	if legacy.Enabled() || legacy.String() != "legacy" {
		t.Fatalf("zero value = %v (enabled %t), want legacy", legacy, legacy.Enabled())
	}
	teams := rollout.EnableTeams()
	if !teams.Enabled() || teams.String() != "teams-v1" {
		t.Fatalf("EnableTeams = %v (enabled %t)", teams, teams.Enabled())
	}
	if legacy == teams {
		t.Fatal("selections compare equal")
	}
}
