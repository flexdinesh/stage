package harness_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

func TestRegistryValidatesDescriptors(t *testing.T) {
	ok := harness.Descriptor{Kind: "a", Name: "A", Sessions: harness.SessionsMachine}
	for name, ds := range map[string][]harness.Descriptor{
		"no kind":                {{Name: "A", Sessions: harness.SessionsMachine}},
		"no name":                {{Kind: "a", Sessions: harness.SessionsMachine}},
		"twice":                  {ok, ok},
		"missing sessions":       {{Kind: "a", Name: "A"}},
		"unknown sessions":       {{Kind: "a", Name: "A", Sessions: "connected"}},
		"empty state reason":     {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, StateReasons: []string{""}}},
		"padded state reason":    {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, StateReasons: []string{" paused "}}},
		"duplicate state reason": {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, StateReasons: []string{"paused", "paused"}}},
		"unknown attention":      {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Attention: "loud"}},
		"unknown signal":         {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Closures: []harness.Closure{{Signal: "merged", Provenance: "harness_merged"}}}},
		"mismatched closure":     {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Closures: []harness.Closure{{Signal: execution.ClosedSettled, Provenance: "harness_archived"}}}},
		"duplicate field":        {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Setup: harness.Setup{Fields: []harness.Field{{ID: "u", Label: "U", Kind: harness.FieldURL}, {ID: "u", Label: "U2", Kind: harness.FieldText}}}}},
		"unknown field kind":     {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Setup: harness.Setup{Fields: []harness.Field{{ID: "u", Label: "U", Kind: "date"}}}}},
		"unlabeled action":       {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Setup: harness.Setup{Actions: []harness.Action{{ID: "go"}}}}},
		"duplicate input":        {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Setup: harness.Setup{Actions: []harness.Action{{ID: "go", Label: "Go", Target: execution.TargetConnection, Callers: []execution.Caller{execution.CallerUser}, Availability: execution.Availability{Available: true}, Input: []harness.Field{{ID: "x", Label: "X", Kind: harness.FieldText}, {ID: "x", Label: "X", Kind: harness.FieldText}}}}}}},
		"wraps nothing":          {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Wraps: &harness.Wraps{}}},
		"blank origin":           {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Wraps: &harness.Wraps{Origins: []string{" "}}}},
		"origin wrapped twice": {{Kind: "a", Name: "A", Sessions: harness.SessionsMachine, Wraps: &harness.Wraps{Origins: []string{"x"}}},
			{Kind: "b", Name: "B", Sessions: harness.SessionsMachine, Wraps: &harness.Wraps{Origins: []string{"x"}}}},
	} {
		if _, err := harness.NewRegistry(ds...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	b := harness.Descriptor{Kind: "b", Name: "B", Sessions: harness.SessionsCloud, LocalProcesses: true, StateReasons: []string{"paused"}, Closures: []harness.Closure{{Signal: execution.ClosedArchived, Provenance: "harness_archived", Via: "via B"}}}
	r, err := harness.NewRegistry(b, ok)
	if err != nil {
		t.Fatal(err)
	}
	if k := r.Kinds(); len(k) != 2 || k[0] != "b" || k[1] != "a" {
		t.Fatalf("kinds %v", k)
	}
	if r.Name("b") != "B" || r.Name("zzz") != "zzz" {
		t.Fatal("names")
	}
	// Unset attention notifies (T3 and OpenCode); a harness opts into silent.
	if d, _ := r.Lookup("a"); d.Attention != harness.AttentionNotify || d.StateReasons == nil {
		t.Fatalf("defaults: attention %q, state reasons %#v", d.Attention, d.StateReasons)
	}
	if c, found := b.Closure(execution.ClosedArchived); !found || c.Via != "via B" {
		t.Fatalf("closure %+v", c)
	}
	if _, found := b.Closure(execution.ClosedSettled); found {
		t.Fatal("undeclared closure")
	}
}

func TestRegistryValidatesLinkSchemes(t *testing.T) {
	descriptor := harness.Descriptor{Kind: "test", Name: "Test", Sessions: harness.SessionsMachine}
	r, err := harness.NewRegistry(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	withoutSchemes, _ := r.Lookup(descriptor.Kind)
	raw, err := json.Marshal(withoutSchemes)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["linkSchemes"]); got != "[]" {
		t.Fatalf("linkSchemes = %q, want []", got)
	}

	valid := []string{"a", "tool+v2.beta-link", "stagecraft"}
	descriptor.LinkSchemes = valid
	r, err = harness.NewRegistry(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	withSchemes, _ := r.Lookup(descriptor.Kind)
	if !slices.Equal(withSchemes.LinkSchemes, valid) {
		t.Fatalf("linkSchemes = %v, want %v", withSchemes.LinkSchemes, valid)
	}

	for _, scheme := range []string{
		"", "2tool", "Tool", "tool:", "tool_name", "tool name", "tool\n", "töol", "a",
		"http", "https", "ftp", "ftps", "mailto", "tel", "javascript", "data", "vbscript", "file", "blob", "about", "stage", "stage-preview",
	} {
		t.Run(fmt.Sprintf("%q", scheme), func(t *testing.T) {
			descriptor.LinkSchemes = []string{"a", scheme}
			_, err := harness.NewRegistry(descriptor)
			if want := fmt.Sprintf("harness test: invalid link scheme %q", scheme); err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
		})
	}
}

// A session whose origin another registered harness wraps is refused,
// naming the wrapper; its own origins, an unknown one or none are not.
func TestRegistryRefusesWrappedSessions(t *testing.T) {
	w := harness.Descriptor{Kind: "w", Name: "Wrapper", Sessions: harness.SessionsMachine, Wraps: &harness.Wraps{Origins: []string{"w-client"}}}
	r := harness.MustRegistry(w, harness.Descriptor{Kind: "a", Name: "Agent", Sessions: harness.SessionsMachine, LocalProcesses: true, Attribution: harness.Attribution{Origin: &harness.Origin{}}})
	if got := r.Refusal("a", "w-client"); got == nil || got.Reason != "This Agent session was started by Wrapper. Stage follows it through Wrapper." {
		t.Fatalf("%+v", got)
	}
	for _, c := range []struct{ kind, origin string }{{"a", ""}, {"a", "cli"}, {"w", "w-client"}} {
		if got := r.Refusal(c.kind, c.origin); got != nil {
			t.Errorf("%+v refused: %v", c, got)
		}
	}
}

func TestProfilePolicy(t *testing.T) {
	none := func(string) string { return "" }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	container := env(map[string]string{harness.ProfileEnv: harness.ProfileContainer})
	cases := []struct {
		name  string
		got   harness.Profile
		want  harness.Profile
		local bool
	}{
		{"managed", harness.ResolveProfile(true, false, none), harness.Profile{Kind: harness.ProfileDesktop, LocalProcesses: true}, true},
		{"foreground", harness.ResolveProfile(false, false, none), harness.Profile{Kind: harness.ProfileServer}, false},
		{"foreground flag", harness.ResolveProfile(false, true, none), harness.Profile{Kind: harness.ProfileServer, LocalProcesses: true}, true},
		{"foreground env", harness.ResolveProfile(false, false, env(map[string]string{harness.LocalHarnessesEnv: "1"})), harness.Profile{Kind: harness.ProfileServer, LocalProcesses: true}, true},
		{"container wins", harness.ResolveProfile(true, true, container), harness.Profile{Kind: harness.ProfileContainer}, false},
	}
	hosted := harness.Descriptor{Kind: "h", Name: "H", Sessions: harness.SessionsMachine, LocalProcesses: true}
	connected := harness.Descriptor{Kind: "c", Name: "C", Sessions: harness.SessionsMachine}
	cloud := harness.Descriptor{Kind: "cloud", Name: "Cloud", Sessions: harness.SessionsCloud}
	cloudWithProcesses := harness.Descriptor{Kind: "cloud-proc", Name: "Cloud proc", Sessions: harness.SessionsCloud, LocalProcesses: true}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, c.got, c.want)
		}
		for _, d := range []harness.Descriptor{hosted, cloudWithProcesses} {
			if a := c.got.Allows(d); a.Available != c.local || (a.Reason == "") != c.local {
				t.Errorf("%s: %s %+v", c.name, d.Kind, a)
			}
		}
		for _, d := range []harness.Descriptor{connected, cloud} {
			if a := c.got.Allows(d); !a.Available {
				t.Errorf("%s: %s %+v", c.name, d.Kind, a)
			}
		}
	}
}

type nopConnector struct{ harness.Connector }

// idConnector serves one active connection.
type idConnector struct {
	harness.Connector
	id int64
}

func (c idConnector) Summary(context.Context) harness.Summary {
	return harness.Summary{ConnectionID: c.id}
}

func TestConnectorsAreCheckedAgainstTheRegistry(t *testing.T) {
	conn := harness.Descriptor{Kind: "svc", Name: "Svc", Sessions: harness.SessionsMachine}
	hosted := harness.Descriptor{Kind: "proc", Name: "Proc", Sessions: harness.SessionsMachine, LocalProcesses: true}
	reg := harness.MustRegistry(conn, hosted)
	one := func(kind string) map[int64]map[string]harness.Connector {
		return map[int64]map[string]harness.Connector{1: {kind: nopConnector{}}}
	}
	if _, err := harness.NewConnectors(reg, one("nope")); err == nil {
		t.Fatal("connector for an unregistered kind accepted")
	}
	// Hosted kinds have connection setup too; the machine decides whether
	// it may host them (machine.Machine.Allows).
	if cs, err := harness.NewConnectors(reg, one("proc")); err != nil {
		t.Fatalf("connector for a hosted kind refused: %v", err)
	} else if _, ok := cs.Get(1, "proc"); !ok {
		t.Fatal("hosted connector missing")
	}
	if _, err := harness.NewConnectors(reg, map[int64]map[string]harness.Connector{0: {"svc": nopConnector{}}}); err == nil {
		t.Fatal("connector for machine 0 accepted")
	}
	cs, err := harness.NewConnectors(reg, one("svc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cs.Get(1, "svc"); !ok {
		t.Fatal("svc connector missing")
	}
	if _, ok := cs.Get(1, "proc"); ok {
		t.Fatal("proc has no connector")
	}
	if _, ok := cs.Get(2, "svc"); ok {
		t.Fatal("machine 2 has no connector")
	}
	var zero harness.Connectors
	zero.Each(func(int64, harness.Descriptor, harness.Connector) { t.Fatal("zero Connectors has none") })
}

func TestConnectorsServeEachMachinesActiveConnection(t *testing.T) {
	a := harness.Descriptor{Kind: "a", Name: "A", Sessions: harness.SessionsMachine}
	b := harness.Descriptor{Kind: "b", Name: "B", Sessions: harness.SessionsMachine}
	reg := harness.MustRegistry(a, b)
	cs, err := harness.NewConnectors(reg, map[int64]map[string]harness.Connector{
		2: {"a": idConnector{id: 21}, "b": idConnector{id: 22}},
		1: {"b": idConnector{id: 12}, "a": idConnector{id: 11}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Machines in id order, kinds in registry order.
	var seen []int64
	cs.Each(func(machine int64, d harness.Descriptor, k harness.Connector) {
		if want := machine*10 + map[string]int64{"a": 1, "b": 2}[d.Kind]; k.Summary(t.Context()).ConnectionID != want {
			t.Fatalf("machine %d %s serves %d", machine, d.Kind, k.Summary(t.Context()).ConnectionID)
		}
		seen = append(seen, k.Summary(t.Context()).ConnectionID)
	})
	if len(seen) != 4 || seen[0] != 11 || seen[1] != 12 || seen[2] != 21 || seen[3] != 22 {
		t.Fatalf("order %v", seen)
	}
	// The same kind on two machines: each machine's connector owns its own
	// active connection.
	if d, k, ok := cs.Owner(t.Context(), 21); !ok || d.Kind != "a" || k.Summary(t.Context()).ConnectionID != 21 {
		t.Fatalf("owner of 21: %v %+v", ok, d)
	}
	if d, k, ok := cs.Owner(t.Context(), 11); !ok || d.Kind != "a" || k.Summary(t.Context()).ConnectionID != 11 {
		t.Fatalf("owner of 11: %v %+v", ok, d)
	}
	if _, _, ok := cs.Owner(t.Context(), 99); ok {
		t.Fatal("unknown connection owned")
	}
}
