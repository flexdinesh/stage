package cli

import (
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
)

func TestMachineStatusCellSaysHowLongOffline(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	at := func(d time.Duration) *time.Time { v := now.Add(-d); return &v }
	linux := "linux"
	cases := []struct {
		name string
		m    client.Machine
		want string
	}{
		{"online", client.Machine{Kind: "remote", Status: "online", Online: true, LastSeenAt: at(0), OS: &linux}, "online"},
		{"local", client.Machine{Kind: "local", Status: "online", Online: true}, "online"},
		{"needs update", client.Machine{Kind: "remote", Status: "needs_update", LastSeenAt: at(time.Minute), OS: &linux}, "needs update"},
		{"minutes", client.Machine{Kind: "remote", Status: "offline", LastSeenAt: at(12*time.Minute + 30*time.Second), OS: &linux}, "offline 12m"},
		{"days", client.Machine{Kind: "remote", Status: "offline", LastSeenAt: at(4*24*time.Hour + time.Hour), OS: &linux}, "offline 4d"},
		{"never seen", client.Machine{Kind: "remote", Status: "offline"}, "offline (never connected)"},
		{"no OS yet", client.Machine{Kind: "remote", Status: "offline", LastSeenAt: at(time.Hour)}, "offline (never connected)"},
		{"older server", client.Machine{Kind: "remote", LastSeenAt: at(2 * time.Hour), OS: &linux}, "offline 2h"},
	}
	for _, c := range cases {
		if got := machineStatusCell(c.m, now); got != c.want {
			t.Errorf("%s: machineStatusCell = %q, want %q", c.name, got, c.want)
		}
	}
}
