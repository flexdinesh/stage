//go:build postgres

package postgres

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type preferences struct{ *runner }

func (t *tx) Preferences() store.Preferences { return preferences{t.r} }

func (r preferences) Get(ctx context.Context, userID int64) (store.PreferencesRow, error) {
	var p store.PreferencesRow
	// A retired default (its machine removed, or replaced without a successor) reads as none.
	err := r.QueryRow(ctx, `SELECT (SELECT c.id FROM harness_connections c WHERE c.id = p.default_connection_id AND c.active),
  (SELECT notify_events FROM notification_preferences WHERE user_id = $1)
FROM preferences p WHERE id = 1`, userID).
		Scan(&p.DefaultConnectionID, &p.NotifyEvents)
	return p, err
}

func (r preferences) SetNotifyEvents(ctx context.Context, userID int64, events []string) error {
	_, err := r.Exec(ctx, `INSERT INTO notification_preferences(user_id, notify_events) VALUES($1, $2)
ON CONFLICT(user_id) DO UPDATE SET notify_events = excluded.notify_events`, userID, jsonArray(events))
	return err
}

func (r preferences) SetDefaultConnection(ctx context.Context, id *int64) error {
	_, err := r.Exec(ctx, `UPDATE preferences SET default_connection_id = $1, updated_at = `+nowSQL+` WHERE id = 1`, id)
	return err
}

type users struct{ *runner }

func (t *tx) Users() store.Users { return users{t.r} }

func (r users) Get(ctx context.Context, id int64) (store.User, error) {
	var u store.User
	err := r.QueryRow(ctx, `SELECT id,display_name,created_at FROM users WHERE id=$1`, id).Scan(&u.ID, &u.DisplayName, &u.CreatedAt)
	return u, notFound(err)
}

func (r preferences) AppIcon(ctx context.Context) (store.AppIconRow, error) {
	var a store.AppIconRow
	err := r.QueryRow(ctx, `SELECT icon_style, icon_color, icon_initials FROM preferences WHERE id = 1`).
		Scan(&a.Style, &a.Color, &a.Initials)
	return a, err
}

func (r preferences) SetAppIcon(ctx context.Context, a store.AppIconRow) error {
	_, err := r.Exec(ctx, `UPDATE preferences SET icon_style = $1, icon_color = $2, icon_initials = $3, updated_at = `+nowSQL+` WHERE id = 1`,
		a.Style, a.Color, a.Initials)
	return err
}

func (r preferences) AppNameSuffix(ctx context.Context) (string, error) {
	var suffix string
	err := r.QueryRow(ctx, `SELECT app_name_suffix FROM preferences WHERE id = 1`).Scan(&suffix)
	return suffix, err
}

func (r preferences) SetAppNameSuffix(ctx context.Context, suffix string) error {
	_, err := r.Exec(ctx, `UPDATE preferences SET app_name_suffix = $1, updated_at = `+nowSQL+` WHERE id = 1`, suffix)
	return err
}
