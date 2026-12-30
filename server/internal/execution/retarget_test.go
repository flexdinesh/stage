package execution_test

import (
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
)

func retargetCaps() execution.Capabilities {
	off := execution.BoolValue(false)
	return execution.Capabilities{
		Permissions: []execution.Choice{{ID: "ask", Availability: execution.Availability{Available: true}}},
		Modes:       []execution.Choice{{ID: "plan", Availability: execution.Availability{Available: true}}},
		Options: []execution.Option{
			{ID: "worktree", Kind: execution.OptionBoolean, Values: []execution.OptionValue{execution.BoolValue(true), off}, Default: &off},
			{ID: "base", Kind: execution.OptionText, DependsOn: &execution.OptionDependency{Option: "worktree", Value: execution.BoolValue(true)}},
		},
		Models: []execution.Model{
			{Choice: execution.Choice{ID: "big", Label: "Big", Availability: execution.Availability{Available: true}}, Options: []execution.Option{
				{ID: "speed", Kind: execution.OptionChoice, Values: []execution.OptionValue{execution.StringValue("fast")}, DependsOn: &execution.OptionDependency{Option: "worktree", Value: execution.BoolValue(true)}},
				{ID: "depth", Kind: execution.OptionChoice, Label: "Depth", Values: []execution.OptionValue{execution.StringValue("low"), execution.StringValue("high")}},
			}},
			{Choice: execution.Choice{ID: "small", Availability: execution.Availability{Available: true}}},
			{Choice: execution.Choice{ID: "gone", Availability: execution.Availability{Reason: "retired"}}},
		},
	}
}

func opt(id string, v execution.OptionValue) execution.ModelOption {
	return execution.ModelOption{ID: id, Value: v}
}

func TestEffortIsFirstChoiceWithoutDependency(t *testing.T) {
	caps := retargetCaps()
	if o, ok := caps.Effort("big"); !ok || o.ID != "depth" {
		t.Fatalf("effort of big: %+v %v", o, ok)
	}
	for _, model := range []string{"small", "", "unknown"} {
		if o, ok := caps.Effort(model); ok {
			t.Fatalf("effort of %q: %+v", model, o)
		}
	}
	c := execution.Config{Options: []execution.ModelOption{opt("depth", execution.StringValue("high"))}}
	if v := caps.EffortValue(c, "big"); v != "high" {
		t.Fatalf("effort value %q", v)
	}
}

func TestFitConfigKeepsWhatTheTargetTakes(t *testing.T) {
	caps := retargetCaps()
	saved := execution.Config{Model: "small", Permission: "ask", Mode: "yolo", Options: []execution.ModelOption{
		opt("worktree", execution.BoolValue(true)), opt("base", execution.StringValue("main")), opt("other", execution.StringValue("x")), opt("effort", execution.StringValue("max")),
	}}
	got, err := caps.FitConfig(saved, "big", "high", true, "effort")
	if err != nil {
		t.Fatal(err)
	}
	want := []execution.ModelOption{opt("worktree", execution.BoolValue(true)), opt("base", execution.StringValue("main")), opt("depth", execution.StringValue("high"))}
	if got.Model != "big" || got.Permission != "ask" || got.Mode != "" || len(got.Options) != len(want) {
		t.Fatalf("fit %+v", got)
	}
	for i := range want {
		if got.Options[i] != want[i] {
			t.Fatalf("options %+v, want %+v", got.Options, want)
		}
	}
	// A dependency no longer met drops its dependent.
	saved.Options = []execution.ModelOption{opt("worktree", execution.BoolValue(false)), opt("base", execution.StringValue("main"))}
	if got, err = caps.FitConfig(saved, "big", "", false, ""); err != nil || len(got.Options) != 1 || got.Options[0].ID != "worktree" {
		t.Fatalf("dependency fit %+v %v", got, err)
	}
}

func TestFitConfigRefusesModelAndEffort(t *testing.T) {
	caps := retargetCaps()
	var fit *execution.FitError
	for _, tc := range []struct {
		model, effort string
		explicit      bool
		field         string
	}{
		{"missing", "", false, "model"},
		{"gone", "", false, "model"},
		{"big", "max", false, "effort"},
		{"big", "max", true, "effort"},
		{"small", "high", true, "effort"},
	} {
		_, err := caps.FitConfig(execution.Config{}, tc.model, tc.effort, tc.explicit, "")
		if !errors.As(err, &fit) || fit.Field != tc.field {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
	// An effort carried to a model with none is dropped, not refused.
	got, err := caps.FitConfig(execution.Config{Options: []execution.ModelOption{opt("depth", execution.StringValue("high"))}}, "small", "high", false, "depth")
	if err != nil || len(got.Options) != 0 {
		t.Fatalf("carried effort %+v %v", got, err)
	}
	// "" is the harness default: the effort option is left out.
	got, err = caps.FitConfig(execution.Config{Options: []execution.ModelOption{opt("depth", execution.StringValue("high"))}}, "big", "", true, "depth")
	if err != nil || len(got.Options) != 0 {
		t.Fatalf("default effort %+v %v", got, err)
	}
}
