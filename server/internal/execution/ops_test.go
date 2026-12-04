package execution

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestSessionOperations(t *testing.T) {
	t.Run("not reported", func(t *testing.T) {
		if got := SessionOperations(nil); got != nil {
			t.Fatalf("SessionOperations(nil) = %v, want nil", got)
		}
		b, err := json.Marshal(Observation{})
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]any
		if err := json.Unmarshal(b, &raw); err != nil {
			t.Fatal(err)
		}
		if _, ok := raw["operations"]; ok {
			t.Fatalf("an observation without session operations serializes them: %s", b)
		}
	})
	t.Run("reported", func(t *testing.T) {
		got := SessionOperations(map[Op]Availability{
			OpSend:  {Reason: "Reply in the other app."},
			OpSteer: {},
			OpQueue: {Available: true},
		})
		want := map[Op]Availability{
			OpSend:  {Reason: "Reply in the other app."},
			OpSteer: {Reason: sessionOpReason},
			OpQueue: {Available: true},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("SessionOperations = %v, want %v", got, want)
		}
	})
	t.Run("only message operations", func(t *testing.T) {
		got := SessionOperations(map[Op]Availability{OpStop: {Reason: "No."}, OpLaunch: {Reason: "No."}})
		if got != nil {
			t.Fatalf("SessionOperations kept operations outside SessionOps: %v", got)
		}
		got = SessionOperations(map[Op]Availability{OpStop: {Reason: "No."}, OpSend: {Reason: "Busy."}})
		if want := map[Op]Availability{OpSend: {Reason: "Busy."}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("SessionOperations = %v, want %v", got, want)
		}
	})
	t.Run("round trip", func(t *testing.T) {
		in := Observation{Operations: map[Op]Availability{OpSend: {Reason: "Busy."}}}
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		var out Observation
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(out.Operations, in.Operations) {
			t.Fatalf("operations round trip = %v, want %v (%s)", out.Operations, in.Operations, b)
		}
	})
}
