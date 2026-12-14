package storetest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

func init() {
	register("NotificationOwnInbox", caseNotificationOwnInbox)
}

// A notification with one recipient reaches only that account, and a Teams
// v1 request (a work viewer on a shared installation) reads only the
// entries its account received (#900). Unrestricted reads are unchanged.
func caseNotificationOwnInbox(t *testing.T, open Factory) {
	s, owner := setup(t, open)
	var memberID int64
	if err := s.WriteAccess(owner, func(r store.Access) error {
		if _, err := db.ConfigureAccessTx(owner, r, ptr(true)); err != nil {
			return err
		}
		now, digest := time.Now(), store.TokenDigest{43}
		if _, err := r.InsertGrant(owner, digest, store.AuthGrant{Purpose: store.GrantSetup, CreatedAt: now, ExpiresAt: now.Add(time.Minute)}); err != nil {
			return err
		}
		if _, err := db.ClaimInstallationTx(owner, r, digest, store.AccountInput{DisplayName: "Owner", Email: "owner@example.test"}, "verifier", now); err != nil {
			return err
		}
		var err error
		memberID, err = r.InsertMember(owner, store.AccountInput{DisplayName: "Member", Email: "member@example.test"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	insert := func(n db.NewNotification) int64 {
		t.Helper()
		id, err := s.InsertNotification(owner, n)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	shared := insert(db.NewNotification{Event: db.EventDone, Title: "Shared", URL: "/tasks/3"})
	private := insert(db.NewNotification{Event: db.EventNeedsInput, Title: "Private", URL: "/tasks/4/session", Recipient: &memberID})

	member, ownerUser := db.WithUser(owner, memberID), db.WithUser(owner, db.DefaultUser)
	if _, err := s.NotificationForDelivery(member, private); err != nil {
		t.Fatalf("recipient delivery: %v", err)
	}
	if _, err := s.NotificationForDelivery(ownerUser, private); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("non-recipient delivery: %v", err)
	}

	ids := func(rows []db.Notification) []int64 {
		out := []int64{}
		for _, n := range rows {
			out = append(out, n.ID)
		}
		return out
	}
	check := func(label string, ctx context.Context, wantRows []int64, wantLatest int64, wantUnread int) {
		t.Helper()
		list, err := s.ListNotifications(ctx, 10, nil)
		if err != nil || !slices.Equal(ids(list), newestFirst(wantRows)) {
			t.Fatalf("%s list %v, %v; want %v", label, ids(list), err, newestFirst(wantRows))
		}
		after, err := s.NotificationsAfter(ctx, 0, 10, false)
		if err != nil || !slices.Equal(ids(after), wantRows) {
			t.Fatalf("%s after %v, %v; want %v", label, ids(after), err, wantRows)
		}
		newest, err := s.NotificationsAfter(ctx, 0, 1, true)
		if err != nil || len(wantRows) > 0 && (len(newest) != 1 || newest[0].ID != wantRows[len(wantRows)-1]) || len(wantRows) == 0 && len(newest) != 0 {
			t.Fatalf("%s newest %v, %v", label, ids(newest), err)
		}
		history, err := s.ListNotificationHistory(ctx, "task:4", 10, nil)
		wantHistory := []int64{}
		for _, id := range wantRows {
			if id == private {
				wantHistory = append(wantHistory, id)
			}
		}
		if err != nil || !slices.Equal(ids(history), wantHistory) {
			t.Fatalf("%s history %v, %v; want %v", label, ids(history), err, wantHistory)
		}
		latest, unread, err := s.NotificationReadState(ctx)
		if err != nil || latest != wantLatest || unread != wantUnread {
			t.Fatalf("%s read state %d, %d, %v; want %d, %d", label, latest, unread, err, wantLatest, wantUnread)
		}
		groups, err := s.ListNotificationGroups(ctx, 10, nil, private, false)
		if err != nil || len(groups) != len(wantRows) {
			t.Fatalf("%s groups %+v, %v; want %d", label, groups, err, len(wantRows))
		}
	}
	// Unrestricted (legacy servers, background work): every entry, as before.
	check("owner", ownerUser, []int64{shared, private}, private, 1)
	check("member", member, []int64{shared, private}, private, 2)
	// A Teams v1 request: only received entries.
	viewer := func(ctx context.Context, account int64) context.Context {
		return db.WithWorkViewer(ctx, db.WorkViewer{TeamID: 1, AccountID: account})
	}
	check("owner viewer", viewer(ownerUser, db.DefaultUser), []int64{shared}, shared, 1)
	check("member viewer", viewer(member, memberID), []int64{shared, private}, private, 2)
	if w, err := s.WaitingWithoutNotifications(viewer(member, memberID), private); err != nil || len(w) != 0 {
		t.Fatalf("viewer waiting sessions %+v, %v", w, err)
	}
}

func newestFirst(ids []int64) []int64 {
	out := slices.Clone(ids)
	slices.Reverse(out)
	return out
}
