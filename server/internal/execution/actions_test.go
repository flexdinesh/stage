package execution

import (
	"reflect"
	"testing"
)

func TestScopedActionsKeepsDeclarations(t *testing.T) {
	yes := Availability{Available: true}
	base := []Action{
		{ID: "trust", Target: TargetProject, Availability: yes},
		{ID: "open", Target: TargetSession, Availability: yes},
	}
	cases := []struct {
		name   string
		scoped []Action
		ok     bool
	}{
		{name: "availability changes", scoped: []Action{{ID: "trust", Target: TargetProject, Availability: Availability{Reason: "Already trusted."}}, base[1]}, ok: true},
		{name: "drops a session action", scoped: []Action{base[0]}},
		{name: "adds an action", scoped: []Action{base[0], base[1], {ID: "extra", Target: TargetSession, Availability: yes}}},
		{name: "reorders", scoped: []Action{base[1], base[0]}},
		{name: "changes target", scoped: []Action{base[0], {ID: "open", Target: TargetProject, Availability: yes}}},
	}
	for _, c := range cases {
		if err := ScopedActions(base, c.scoped); (err == nil) != c.ok {
			t.Errorf("%s: err %v, want ok %v", c.name, err, c.ok)
		}
	}
}

func TestApplyActionStatesOnlyRulesSessionActionsOut(t *testing.T) {
	yes := Availability{Available: true}
	declared := []Action{
		{ID: "archive", Target: TargetSession, Availability: yes},
		{ID: "settle", Target: TargetSession, Availability: yes},
		{ID: "later", Target: TargetSession, Availability: Availability{Reason: "Connect first."}},
		{ID: "open", Target: TargetProject, Availability: yes},
	}
	if got := ApplyActionStates(declared, nil); !reflect.DeepEqual(got, declared) {
		t.Fatalf("no states changed %+v", got)
	}
	got := ApplyActionStates(declared, []ActionState{
		{ID: "archive", Availability: Availability{Reason: "Already archived."}},
		{ID: "settle", Availability: Availability{Reason: "  "}},
		{ID: "later", Availability: yes},
		{ID: "open", Availability: Availability{Reason: "Not a session action."}},
		{ID: "unknown", Availability: Availability{Reason: "Ignored."}},
	})
	want := []Availability{
		{Reason: "Already archived."},
		{Reason: "The harness cannot run this action for this session."},
		{Reason: "Connect first."},
		yes,
	}
	for i, a := range got {
		if a.Availability != want[i] {
			t.Errorf("%s = %+v, want %+v", a.ID, a.Availability, want[i])
		}
	}
	if !declared[0].Availability.Available {
		t.Fatal("declarations were mutated")
	}
}

// An available state may require a confirmation for its session; an
// unavailable one never adds one.
func TestApplyActionStatesConfirm(t *testing.T) {
	yes := Availability{Available: true}
	declared := []Action{
		{ID: "open", Target: TargetSession, Availability: yes},
		{ID: "stop", Target: TargetSession, Availability: yes, Confirm: "Declared."},
		{ID: "later", Target: TargetSession, Availability: Availability{Reason: "Connect first."}},
	}
	got := ApplyActionStates(declared, []ActionState{
		{ID: "open", Availability: yes, Confirm: "Interrupts the turn."},
		{ID: "stop", Availability: Availability{Reason: "Stopped."}, Confirm: "Ignored."},
		{ID: "later", Availability: yes, Confirm: "Ignored."},
	})
	want := []string{"Interrupts the turn.", "Declared.", ""}
	for i, a := range got {
		if a.Confirm != want[i] {
			t.Errorf("%s confirm = %q, want %q", a.ID, a.Confirm, want[i])
		}
	}
	if got[1].Availability.Available || got[2].Availability.Available {
		t.Fatalf("availability changed: %+v", got)
	}
	if declared[0].Confirm != "" {
		t.Fatal("declarations were mutated")
	}
}
