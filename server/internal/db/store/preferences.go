package store

import (
	"context"
	"time"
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

// User is a person who creates work. Sign-in identities (identities table)
// map to a user later; machine tokens are machine principals, never users.
type User struct {
	ID          int64     `json:"id"`
	DisplayName string    `json:"displayName"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Users is the users repository.
type Users interface {
	Get(ctx context.Context, id int64) (User, error)
}
