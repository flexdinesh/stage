package store

import (
	"encoding/json"
	"testing"
)

func TestAttributionColumn(t *testing.T) {
	// A resolved display name may travel over the API. Storage always
	// resolves it again from the user ID and never persists the old name.
	a := Attribution{Actor: Actor{Kind: "human", UserID: 7, DisplayName: "Jane"}}
	value, err := AttributionColumn(a).Value()
	if err != nil {
		t.Fatal(err)
	}
	var got Attribution
	if err := (*AttributionColumn)(&got).Scan(value); err != nil {
		t.Fatal(err)
	}
	if got.Actor != (Actor{Kind: "human", UserID: 7}) {
		t.Fatalf("stored actor = %+v", got.Actor)
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &got); err != nil || got.Actor.DisplayName != "Jane" {
		t.Fatalf("wire attribution = %s, err = %v", raw, err)
	}
	if err := (*AttributionColumn)(&got).Scan(nil); err != nil || got.Actor != (Actor{Kind: "historical"}) {
		t.Fatalf("historical actor = %+v, err = %v", got.Actor, err)
	}
}
