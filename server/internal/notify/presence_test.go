package notify

import (
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

func TestPresenceTTL(t *testing.T) {
	p := NewPresence()
	now := time.Unix(1000, 0)
	p.now = func() time.Time { return now }
	if active, _ := p.Active(db.DefaultUser); active {
		t.Fatal("active with no reports")
	}
	p.Report(db.DefaultUser, "tab-1", "https://push/a", true)
	p.Report(db.DefaultUser, "desktop", "", true)
	active, here := p.Active(db.DefaultUser)
	if !active || !here["https://push/a"] || len(here) != 1 {
		t.Fatalf("active %v endpoints %v", active, here)
	}
	if active, _ := p.Active(db.DefaultUser + 1); active {
		t.Fatal("another account counts as active")
	}
	p.Report(db.DefaultUser, "tab-1", "", false)
	if active, here := p.Active(db.DefaultUser); !active || len(here) != 0 {
		t.Fatalf("after tab-1 left: %v %v", active, here)
	}
	now = now.Add(PresenceTTL + time.Second)
	if active, _ := p.Active(db.DefaultUser); active {
		t.Fatal("stale heartbeat still active")
	}
}
