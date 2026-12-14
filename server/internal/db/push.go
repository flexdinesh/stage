package db

import (
	"context"
	"crypto/rand"
	"errors"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

type (
	VAPIDKeys        = store.VAPIDKeys
	PushSubscription = store.PushSubscription
)

// VAPIDKeys returns the stored key pair, generating it on first use.
// Concurrent first calls agree (insert-if-absent, then read).
func (s *Store) VAPIDKeys(ctx context.Context) (VAPIDKeys, error) {
	k, err := read(ctx, s, func(tx store.Tx) (VAPIDKeys, error) { return tx.Push().VAPIDKeys(ctx) })
	if err == nil || !errors.Is(err, ErrNotFound) {
		return k, err
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return k, err
	}
	return write(ctx, s, func(tx store.Tx) (VAPIDKeys, error) {
		if err := tx.Push().InsertVAPIDKeys(ctx, VAPIDKeys{PublicKey: pub, PrivateKey: priv}); err != nil {
			return VAPIDKeys{}, err
		}
		return tx.Push().VAPIDKeys(ctx)
	})
}

// pushTeam is the team a browser session's device binds to: a Teams v1
// request's verified team (#903), 0 elsewhere (legacy servers, personal
// subscriptions).
func pushTeam(ctx context.Context, sessionID int64) int64 {
	if v, ok := WorkViewerFrom(ctx); ok && sessionID != 0 && !v.System {
		return v.TeamID
	}
	return 0
}

// UpsertPushSubscription inserts or refreshes (keys, user agent) by endpoint.
// On a Teams v1 request the device delivers for the request's team only;
// enabling it in another team moves it there and rotates its binding,
// while a refresh in the same team keeps it (#903).
func (s *Store) UpsertPushSubscription(ctx context.Context, sessionID int64, endpoint, p256dh, auth, userAgent string) error {
	sub := PushSubscription{SessionID: sessionID, Endpoint: endpoint, P256dh: p256dh, Auth: auth, UserAgent: userAgent, TeamID: pushTeam(ctx, sessionID)}
	if sessionID != 0 {
		sub.Binding = rand.Text()
	}
	return s.e.Write(ctx, func(tx store.Tx) error {
		return tx.Push().UpsertSubscription(ctx, sub)
	})
}

// DeletePushSubscription removes a subscription (no error when unknown). On
// a Teams v1 request only a device bound to the request's team.
func (s *Store) DeletePushSubscription(ctx context.Context, sessionID int64, endpoint string) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		return tx.Push().DeleteSubscription(ctx, sessionID, endpoint, pushTeam(ctx, sessionID))
	})
}

// GetPushSubscription returns ErrNotFound for an unknown endpoint, or on a
// Teams v1 request one bound to another team.
func (s *Store) GetPushSubscription(ctx context.Context, sessionID int64, endpoint string) (PushSubscription, error) {
	return read(ctx, s, func(tx store.Tx) (PushSubscription, error) {
		return tx.Push().GetSubscription(ctx, sessionID, endpoint, pushTeam(ctx, sessionID))
	})
}

// PushDelivery resolves a reference against the current browser session and
// its inbox. Event zero is an explicit test notification. shared (a shared
// server, #903) resolves it in the binding's team only: the account must
// still be an active member, see the event and hold its unread receipt;
// the badge counts that team's unread groups. team is the binding's team
// (0 on a personal server).
func (s *Store) PushDelivery(ctx context.Context, sessionID int64, binding string, eventID int64, shared bool) (n Notification, badge int, team int64, err error) {
	err = s.e.Read(ctx, func(tx store.Tx) error {
		sub, err := tx.Push().GetBinding(ctx, sessionID, binding)
		if err != nil {
			return err
		}
		if sub.UserID != ActingUser(ctx) {
			return ErrNotFound
		}
		var v *store.InboxViewer
		if shared {
			if v, err = pushViewer(ctx, tx, sub); err != nil {
				return err
			}
			team = sub.TeamID
		}
		if eventID != 0 {
			n, err = tx.Notifications().ForDelivery(ctx, sub.UserID, eventID, v)
			if err != nil {
				return err
			}
		}
		badge, err = tx.Notifications().UnreadCount(ctx, sub.UserID, v)
		return err
	})
	return
}

// NotificationForPush returns event id when sub may still receive it on a
// Teams v1 server (#903): sub is bound to a team whose active member sees
// the event now and holds its unread receipt. ErrNotFound otherwise.
func (s *Store) NotificationForPush(ctx context.Context, sub PushSubscription, id int64) (Notification, error) {
	return read(ctx, s, func(tx store.Tx) (Notification, error) {
		v, err := pushViewer(ctx, tx, sub)
		if err != nil {
			return Notification{}, err
		}
		return tx.Notifications().ForDelivery(ctx, sub.UserID, id, v)
	})
}

// pushViewer is sub's verified inbox scope: its bound team and account.
// An unbound device (a personal subscription, or a legacy binding not
// re-enabled) and a lost membership read as ErrNotFound.
func pushViewer(ctx context.Context, tx store.Tx, sub PushSubscription) (*store.InboxViewer, error) {
	if sub.TeamID == 0 || sub.SessionID == 0 {
		return nil, ErrNotFound
	}
	v, err := verifiedInbox(ctx, tx, WorkViewer{TeamID: sub.TeamID, AccountID: sub.UserID})
	if errors.Is(err, ErrNoTeamScope) {
		return nil, ErrNotFound
	}
	return v, err
}

func (s *Store) ListPushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	return read(ctx, s, func(tx store.Tx) ([]PushSubscription, error) { return tx.Push().ListSubscriptions(ctx) })
}

func (s *Store) PruneInactivePushBindings(ctx context.Context) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Push().PruneInactiveBindings(ctx) })
}

// RecordPushResult stores a send outcome: errMsg nil = success.
func (s *Store) RecordPushResult(ctx context.Context, sub PushSubscription, errMsg *string) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Push().RecordResult(ctx, sub, errMsg) })
}

func (s *Store) DeleteExpiredPushSubscription(ctx context.Context, sub PushSubscription) error {
	return s.e.Write(ctx, func(tx store.Tx) error { return tx.Push().DeleteExpired(ctx, sub) })
}
