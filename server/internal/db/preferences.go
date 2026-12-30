package db

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Preferences: DefaultConnectionID is the connection new tasks start on (nil =
// none, or its connection is no longer active). Each connection pins its own
// new-task model (HarnessConnection.NewTaskConfig). NotifyEvents controls
// which events notify the acting user.
type Preferences struct {
	DefaultConnectionID *int64              `json:"defaultConnectionId"`
	NotifyEvents        []NotificationEvent `json:"notifyEvents"`
}

// eventList names the valid events for errors.
var eventList = func() string {
	names := make([]string, len(NotificationEvents))
	for i, e := range NotificationEvents {
		names[i] = string(e)
	}
	return strings.Join(names, ", ")
}()

func (s *Store) GetPreferences(ctx context.Context) (Preferences, error) {
	return read(ctx, s, func(tx store.Tx) (Preferences, error) { return getPreferences(ctx, tx) })
}

func getPreferences(ctx context.Context, tx store.Tx) (Preferences, error) {
	row, err := tx.Preferences().Get(ctx, ActingUser(ctx))
	p := Preferences{DefaultConnectionID: row.DefaultConnectionID}
	if err == nil {
		var ok bool
		if p.DefaultConnectionID, ok, err = teamDefaultConnection(ctx, tx); !ok && err == nil {
			p.DefaultConnectionID = row.DefaultConnectionID
		}
	}
	// Display order (migrations append new events at the end). No saved
	// filter reads as the default one.
	p.NotifyEvents = make([]NotificationEvent, 0, len(NotificationEvents))
	for _, e := range NotificationEvents {
		if row.NotifyEvents == nil && slices.Contains(DefaultNotifyEvents, e) || slices.Contains(row.NotifyEvents, string(e)) {
			p.NotifyEvents = append(p.NotifyEvents, e)
		}
	}
	return p, err
}

// SetNotifyEvents stores the notification filter (deduplicated, display
// order). ErrInvalid for a state that cannot notify.
func (s *Store) SetNotifyEvents(ctx context.Context, events []NotificationEvent) (Preferences, error) {
	for _, e := range events {
		if e == "settled" {
			return Preferences{}, Invalid("event settled was removed in API v9; use completed (want %s)", eventList)
		}
		if !slices.Contains(NotificationEvents, e) {
			return Preferences{}, Invalid("invalid event %q (want %s)", e, eventList)
		}
	}
	stored := make([]string, 0, len(events))
	for _, e := range NotificationEvents {
		if slices.Contains(events, e) {
			stored = append(stored, string(e))
		}
	}
	return write(ctx, s, func(tx store.Tx) (Preferences, error) {
		if err := tx.Preferences().SetNotifyEvents(ctx, ActingUser(ctx), stored); err != nil {
			return Preferences{}, err
		}
		return getPreferences(ctx, tx)
	})
}

// SetDefaultConnection makes an active connection the one new tasks start on
// (nil clears it). ErrInvalid for an unknown or replaced connection. On a
// Teams request it sets the viewer's team's default, which must be an
// active connection of the team the caller may use now; the default team's
// is also written to the installation preference, so reconciliation keeps
// it.
func (s *Store) SetDefaultConnection(ctx context.Context, id *int64) (Preferences, error) {
	if _, ok := WorkViewerFrom(ctx); ok {
		return write(ctx, s, func(tx store.Tx) (Preferences, error) {
			if err := setTeamDefaultConnection(ctx, tx, id); err != nil {
				return Preferences{}, err
			}
			return getPreferences(ctx, tx)
		})
	}
	if id != nil {
		active, err := s.ConnectionActive(*id)
		if err != nil {
			return Preferences{}, err
		}
		if !active {
			return Preferences{}, Invalid("Only an active connection can be the default.")
		}
	}
	return write(ctx, s, func(tx store.Tx) (Preferences, error) {
		if err := tx.Preferences().SetDefaultConnection(ctx, id); err != nil {
			return Preferences{}, err
		}
		return getPreferences(ctx, tx)
	})
}

// teamDefaultConnection is the viewer's team's default connection when the
// caller may use it now (ADR 0033: a default is never authority, and an
// inaccessible one reads as none). ok false without a viewer.
func teamDefaultConnection(ctx context.Context, tx store.Tx) (*int64, bool, error) {
	c, err := loadCatalogScope(ctx, tx)
	if err != nil || !c.viewer {
		return nil, c.viewer, err
	}
	id, ok, err := tx.Scopes().TeamDefaultConnection(ctx, c.team)
	if err != nil || !ok {
		return nil, true, err
	}
	usable, err := usableDefault(ctx, tx, c, id)
	if err != nil || !usable {
		return nil, true, err
	}
	return &id, true, nil
}

// usableDefault: connection is active, the team's, and usable by the caller.
func usableDefault(ctx context.Context, tx store.Tx, c catalogScope, id int64) (bool, error) {
	team, err := tx.Scopes().ConnectionTeam(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !c.connection(team, id) {
		return false, nil
	}
	conn, err := tx.Connections().Get(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && conn.Active && conn.ForgottenAt == nil, err
}

func setTeamDefaultConnection(ctx context.Context, tx store.Tx, id *int64) error {
	c, err := loadCatalogScope(ctx, tx)
	if err != nil {
		return err
	}
	if id != nil {
		usable, err := usableDefault(ctx, tx, c, *id)
		if err != nil {
			return err
		}
		if !usable {
			return Invalid("Only an active connection can be the default.")
		}
	}
	if err := tx.Preferences().SetTeamDefaultConnection(ctx, c.team, id); err != nil {
		return err
	}
	def, err := tx.Access().DefaultTeam(ctx)
	if err != nil || def.ID != c.team {
		return err
	}
	return tx.Preferences().SetDefaultConnection(ctx, id)
}

// AppIcon is the installation's app icon choice (docs/storage.md
// "Migrations", 0078). The API validates it against the palette.
type AppIcon = store.AppIconRow

// GetAppIcon reads the app icon choice.
func (s *Store) GetAppIcon(ctx context.Context) (AppIcon, error) {
	return read(ctx, s, func(tx store.Tx) (AppIcon, error) { return tx.Preferences().AppIcon(ctx) })
}

// SetAppIcon stores the app icon choice and reads it back.
func (s *Store) SetAppIcon(ctx context.Context, icon AppIcon) (AppIcon, error) {
	return write(ctx, s, func(tx store.Tx) (AppIcon, error) {
		if err := tx.Preferences().SetAppIcon(ctx, icon); err != nil {
			return AppIcon{}, err
		}
		return tx.Preferences().AppIcon(ctx)
	})
}

// GetAppNameSuffix reads the optional app name suffix (docs/storage.md
// "Migrations", 0079): "" names the app "Stage". The API normalizes it.
func (s *Store) GetAppNameSuffix(ctx context.Context) (string, error) {
	return read(ctx, s, func(tx store.Tx) (string, error) { return tx.Preferences().AppNameSuffix(ctx) })
}

// SetAppNameSuffix stores the app name suffix and reads it back.
func (s *Store) SetAppNameSuffix(ctx context.Context, suffix string) (string, error) {
	return write(ctx, s, func(tx store.Tx) (string, error) {
		if err := tx.Preferences().SetAppNameSuffix(ctx, suffix); err != nil {
			return "", err
		}
		return tx.Preferences().AppNameSuffix(ctx)
	})
}
