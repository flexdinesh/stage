package workerchan_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/workerchan"
)

func TestChannelOfAndTargets(t *testing.T) {
	for v, want := range map[string]string{
		"0.1.0": workerchan.ChannelStable, "12.0.3": workerchan.ChannelStable,
		"0.0.0-dev.gabc123": workerchan.ChannelDev, "dev": workerchan.ChannelDev, "": workerchan.ChannelDev, "01.2.3": workerchan.ChannelDev,
	} {
		if got := workerchan.ChannelOf(v); got != want {
			t.Errorf("ChannelOf(%q) = %s, want %s", v, got, want)
		}
	}
	sha := "0123456789abcdef0123456789abcdef01234567"
	cases := []struct {
		channel, to string
		ok          bool
	}{
		{workerchan.ChannelStable, "1.2.3", true},
		{workerchan.ChannelStable, "v1.2.3", false},
		{workerchan.ChannelStable, "1.2.3-rc.1", false},
		{workerchan.ChannelStable, sha, false},
		{workerchan.ChannelDev, sha, true},
		{workerchan.ChannelDev, sha[:12], false},
		{workerchan.ChannelDev, sha + "-dirty", false},
		{workerchan.ChannelDev, "1.2.3", false},
		{"beta", "1.2.3", false},
	}
	for _, c := range cases {
		if got := workerchan.ValidTarget(c.channel, c.to); got != c.ok {
			t.Errorf("ValidTarget(%s, %q) = %v", c.channel, c.to, got)
		}
	}
}

func TestReadyBuildRoundTrip(t *testing.T) {
	done := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	in := workerchan.Ready{Kinds: []string{}, ChannelKinds: []string{workerchan.KindWorkerUpdate}, Connections: []workerchan.Connection{},
		Build: &workerchan.Build{Identity: "stage", Version: "0.1.0", Commit: "abc", Channel: "stable", Mode: "headless", Updatable: true,
			LastUpdate: &workerchan.UpdateRecord{Target: "0.1.0", Channel: "stable", State: workerchan.UpdateSucceeded, StartedAt: done.Add(-time.Minute), FinishedAt: &done}}}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out workerchan.Ready
	if err := json.Unmarshal(b, &out); err != nil || !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip: %v\n%+v\n%+v", err, in, out)
	}
	// An older worker's ready has no build.
	var old workerchan.Ready
	if err := json.Unmarshal([]byte(`{"kinds":[],"channelKinds":[],"connections":[]}`), &old); err != nil || old.Build != nil {
		t.Fatalf("old ready: %v %+v", err, old.Build)
	}
}
