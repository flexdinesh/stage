package storetest

import (
	"errors"
	"slices"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("NotifyEvents", caseNotifyEvents)
	register("AppIcon", caseAppIcon)
	register("AppNameSuffix", caseAppNameSuffix)
}

// caseAppNameSuffix: the installation starts with no suffix; a suffix is
// stored and read back, and clears; the app icon is untouched.
func caseAppNameSuffix(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	if got, err := s.GetAppNameSuffix(ctx); err != nil || got != "" {
		t.Fatalf("default suffix %q, %v", got, err)
	}
	if got, err := s.SetAppNameSuffix(ctx, "work"); err != nil || got != "work" {
		t.Fatalf("set %q, %v", got, err)
	}
	if got, err := s.GetAppNameSuffix(ctx); err != nil || got != "work" {
		t.Fatalf("read back %q, %v", got, err)
	}
	if icon, err := s.GetAppIcon(ctx); err != nil || icon != (db.AppIcon{Style: "default", Color: "ink"}) {
		t.Fatalf("icon %+v, %v", icon, err)
	}
	if got, err := s.SetAppNameSuffix(ctx, ""); err != nil || got != "" {
		t.Fatalf("clear %q, %v", got, err)
	}
}

// caseAppIcon: the installation starts on the stock icon; a choice is
// stored whole and read back; an unknown style is refused.
func caseAppIcon(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	icon, err := s.GetAppIcon(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if icon != (db.AppIcon{Style: "default", Color: "ink"}) {
		t.Fatalf("default icon %+v", icon)
	}
	want := db.AppIcon{Style: "tile_badge", Color: "teal", Initials: "CB"}
	if icon, err = s.SetAppIcon(ctx, want); err != nil || icon != want {
		t.Fatalf("set %+v, %v", icon, err)
	}
	want = db.AppIcon{Style: "tile", Color: "ember"}
	if icon, err = s.SetAppIcon(ctx, want); err != nil || icon != want {
		t.Fatalf("reset initials %+v, %v", icon, err)
	}
	if _, err := s.SetAppIcon(ctx, db.AppIcon{Style: "round", Color: "ink"}); err == nil {
		t.Fatal("stored an unknown style")
	}
	if icon, err = s.GetAppIcon(ctx); err != nil || icon != want {
		t.Fatalf("a refused write changed %+v, %v", icon, err)
	}
}

func caseNotifyEvents(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.GetPreferences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The owner's filter, extended by migration 0053 (schedule_started opt-in), 0106 and 0109.
	all := []db.NotificationEvent{db.EventNeedsInput, db.EventFailed, db.EventReady, db.EventCompleted, db.EventAgentMessage, db.EventTreeCompleted, db.EventScheduleSkipped, db.EventDone, db.EventUpdateBlocked}
	if !slices.Equal(p.NotifyEvents, all) {
		t.Fatalf("default %v, want %v", p.NotifyEvents, all)
	}

	// Deduplicated, stored in display order.
	p, err = s.SetNotifyEvents(ctx, []db.NotificationEvent{db.EventScheduleStarted, db.EventReady, db.EventFailed, db.EventNeedsInput, db.EventFailed})
	if err != nil {
		t.Fatal(err)
	}
	if want := []db.NotificationEvent{db.EventNeedsInput, db.EventFailed, db.EventReady, db.EventScheduleStarted}; !slices.Equal(p.NotifyEvents, want) {
		t.Fatalf("set %v, want %v", p.NotifyEvents, want)
	}

	// Empty = all off (not nil in JSON).
	p, err = s.SetNotifyEvents(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.NotifyEvents == nil || len(p.NotifyEvents) != 0 {
		t.Fatalf("cleared %#v", p.NotifyEvents)
	}

	var inv *db.InvalidError
	if _, err := s.SetNotifyEvents(ctx, []db.NotificationEvent{"running"}); !errors.As(err, &inv) {
		t.Fatalf("running: %v, want InvalidError", err)
	}
	if _, err := s.SetNotifyEvents(ctx, []db.NotificationEvent{"settled"}); !errors.As(err, &inv) || err.Error() != "event settled was removed in API v9; use completed (want needs_input, failed, ready, completed, agent_message, tree_completed, schedule_started, schedule_skipped, done, update_blocked)" {
		t.Fatalf("removed event: %v", err)
	}
	if p, _ = s.GetPreferences(ctx); len(p.NotifyEvents) != 0 {
		t.Fatalf("invalid set changed filter: %v", p.NotifyEvents)
	}
}
