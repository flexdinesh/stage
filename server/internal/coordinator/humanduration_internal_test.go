package coordinator

import (
	"testing"
	"time"
)

// The claim brief names the stale time as a person writes it.
func TestHumanDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		2 * time.Hour:                 "2h",
		45 * time.Minute:              "45m",
		90 * time.Minute:              "1h30m",
		90 * time.Second:              "1m30s",
		24*time.Hour + 30*time.Second: "24h0m30s",
	} {
		if got := humanDuration(d); got != want {
			t.Errorf("humanDuration(%s) = %q, want %q", d, got, want)
		}
	}
}
