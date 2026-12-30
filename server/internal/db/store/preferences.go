package store

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// PreferencesRow holds the active default connection and the user's stored
// notification filter (nil when the user has never set a filter).
type PreferencesRow struct {
	DefaultConnectionID *int64
	NotifyEvents        []string
}

// AppIconRow is the installation's app icon choice: a style, a palette color
// id and badge initials ("" derives them from the local machine's label).
type AppIconRow struct {
	Style    string
	Color    string
	Initials string
}

// Preferences stores the installation default connection, app icon and app
// name suffix, and per-user notification filters.
type Preferences interface {
	Get(ctx context.Context, userID int64) (PreferencesRow, error)
	SetNotifyEvents(ctx context.Context, userID int64, events []string) error
	SetDefaultConnection(ctx context.Context, id *int64) error
	// SetTeamDefaultConnection stores team's own default connection (nil
	// clears it). The connection must be the team's.
	SetTeamDefaultConnection(ctx context.Context, team int64, id *int64) error
	AppIcon(ctx context.Context) (AppIconRow, error)
	SetAppIcon(ctx context.Context, icon AppIconRow) error
	// AppNameSuffix is the optional app name suffix ("" names the app
	// "Stage").
	AppNameSuffix(ctx context.Context) (string, error)
	SetAppNameSuffix(ctx context.Context, suffix string) error
}

type User = contract.User

// Users is the users repository.
type Users interface {
	Get(ctx context.Context, id int64) (User, error)
}
