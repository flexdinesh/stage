package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/jobs"
)

// Web Push runs on the Queue (docs/api/notifications.md "Push delivery"):
//
//	entry commits ─ push.entry ─┬─ push.send, one per device
//	                            └─ push.held, one per account in active use ─ push.send
//
// Each step commits its follow-ups with its own completion, so a crash
// repeats a step but never fans out twice, and a retry touches one device.
const (
	jobEntry = "push.entry"
	jobHeld  = "push.held"
	jobSend  = "push.send"
)

// pushArgs are a push job's arguments: ids only. Everything else is read when
// the job runs.
type pushArgs struct {
	Entry int64 `json:"entry"`
	// Account and Subscription narrow a held job to one account, and a send
	// job to one of its devices.
	Account      int64 `json:"account,omitempty"`
	Subscription int64 `json:"subscription,omitempty"`
	// Live is the entry's one recipient when it is session-private (#900).
	Live *db.LiveRecipient `json:"live,omitempty"`
}

const (
	// presenceSettles is how long after a start presence is unknown: clients
	// in active use have reported again by then.
	presenceSettles = PresenceTTL
	// pushTTL is how long a push service keeps an accepted push for a device
	// that is offline.
	pushTTL = 24 * time.Hour
	// testTTL is pushTTL for a test notification.
	testTTL = 5 * time.Minute
	// hostLimit bounds the requests in flight to one push service, so a slow
	// one leaves workers for the others. A send waits hostWait for a turn,
	// then goes back to the queue for hostRetry.
	hostLimit = 4
	hostWait  = time.Second
	hostRetry = 5 * time.Second
)

// MaxAge is how long after an event Stage still tries to send its push. A
// push service that accepted it keeps it for pushTTL.
func MaxAge(ev db.NotificationEvent) time.Duration {
	if TierFor(ev) == TierQuiet {
		return 30 * time.Minute
	}
	return time.Hour
}

// enqueuePush queues saved entry id's push in tx, the transaction that saves
// it. An event reported late (a worker's replay) may be too old already.
func (n *Notifier) enqueuePush(ctx context.Context, tx *db.Store, id int64, rec db.NewNotification, live *db.LiveRecipient) error {
	now := n.now()
	at := now
	if rec.ObservedAt != nil && rec.ObservedAt.Before(now) {
		at = *rec.ObservedAt
	}
	expires := at.Add(MaxAge(rec.Event))
	if !expires.After(now) {
		return nil
	}
	return enqueue(ctx, tx, now, jobEntry, pushArgs{Entry: id, Live: live}, now, &expires)
}

func enqueue(ctx context.Context, tx *db.Store, now time.Time, kind string, args pushArgs, runAt time.Time, expires *time.Time) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	j := db.NewJob{Kind: kind, Args: raw, RunAt: runAt, ExpiresAt: expires}
	if kind == jobSend {
		j.UniqueKey = strconv.FormatInt(args.Entry, 10) + "/" + strconv.FormatInt(args.Subscription, 10)
	}
	_, _, err = tx.EnqueueJob(ctx, now, j)
	return err
}

// Handlers run Web Push delivery.
func (n *Notifier) Handlers() []jobs.Handler {
	handler := func(kind string, run func(context.Context, db.Job, pushArgs) (jobs.Done, error)) jobs.Handler {
		return jobs.Handler{Kind: kind, MaxAttempts: 20, Timeout: n.SendTimeout + 10*time.Second,
			Backoff: jobs.Backoff{Base: 10 * time.Second, Max: 10 * time.Minute},
			Run: func(ctx context.Context, job db.Job) (jobs.Done, error) {
				var args pushArgs
				if err := json.Unmarshal(job.Args, &args); err != nil {
					return nil, jobs.Discard(fmt.Errorf("decode args: %w", err))
				}
				// A job left from before this start must not take the empty
				// presence for "nobody is here".
				if known := n.started.Add(presenceSettles); job.CreatedAt.Before(n.started) && n.now().Before(known) {
					return nil, jobs.Postpone(known.Sub(n.now()))
				}
				return run(ctx, job, args)
			}}
	}
	return []jobs.Handler{handler(jobEntry, n.runEntry), handler(jobHeld, n.runHeld), handler(jobSend, n.runSend)}
}

// runEntry fans an entry out per account (docs/api/notifications.md
// "Presence"): with no client of the account active, to every device now;
// while one is, a quiet event is not pushed (its inbox, stream and badge
// still update) and a loud or normal one waits for Hold.
func (n *Notifier) runEntry(ctx context.Context, job db.Job, args pushArgs) (jobs.Done, error) {
	accounts, tier, err := n.devices(ctx, args)
	if err != nil || len(accounts) == 0 {
		return nil, err
	}
	return func(ctx context.Context, tx *db.Store) error {
		now := n.now()
		for account, subs := range accounts {
			if active, _ := n.presence(account); !active {
				if err := n.enqueueSends(ctx, tx, job, args, subs, nil); err != nil {
					return err
				}
			} else if tier != TierQuiet {
				held := pushArgs{Entry: args.Entry, Account: account, Live: args.Live}
				if err := enqueue(ctx, tx, now, jobHeld, held, now.Add(n.Hold), job.ExpiresAt); err != nil {
					return err
				}
			}
		}
		return nil
	}, nil
}

// runHeld ends an account's hold: the entry, if still worth pushing, goes to
// the account's devices not in active use now.
func (n *Notifier) runHeld(ctx context.Context, job db.Job, args pushArgs) (jobs.Done, error) {
	accounts, _, err := n.devices(ctx, args)
	if err != nil || len(accounts) == 0 {
		return nil, err
	}
	return func(ctx context.Context, tx *db.Store) error {
		_, here := n.presence(args.Account)
		return n.enqueueSends(ctx, tx, job, args, accounts[args.Account], here)
	}, nil
}

// enqueueSends queues one send per device, skipping endpoints in skip.
func (n *Notifier) enqueueSends(ctx context.Context, tx *db.Store, job db.Job, args pushArgs, subs []db.PushSubscription, skip map[string]bool) error {
	now := n.now()
	for _, sub := range subs {
		if skip[sub.Endpoint] {
			continue
		}
		send := pushArgs{Entry: args.Entry, Account: sub.UserID, Subscription: sub.ID, Live: args.Live}
		if err := enqueue(ctx, tx, now, jobSend, send, now, job.ExpiresAt); err != nil {
			return err
		}
	}
	return nil
}

// runSend pushes an entry to one device, after checking again that it may and
// should still go there.
func (n *Notifier) runSend(ctx context.Context, job db.Job, args pushArgs) (jobs.Done, error) {
	sub, err := n.store.PushSubscriptionByID(ctx, args.Subscription)
	if errors.Is(err, db.ErrNotFound) || err == nil && sub.UserID != args.Account {
		return nil, nil // removed, signed out, or another account's now
	}
	if err != nil {
		return nil, err
	}
	if ok, err := n.liveReadable(ctx, args.Live); err != nil || !ok {
		return nil, err
	}
	row, ok, err := n.deliverable(ctx, sub, args.Entry)
	if err != nil || !ok {
		return nil, err
	}
	// The account may have become active since: the presence rules again.
	if active, here := n.presence(sub.UserID); here[sub.Endpoint] || active && TierFor(row.Event) == TierQuiet {
		return nil, nil
	}
	var message any = PushReference{Binding: sub.Binding, EventID: args.Entry}
	if sub.Binding == "" {
		badge, err := n.store.NeedsInputCount(ctx)
		if err != nil {
			return nil, err
		}
		message = n.payloadOf(ctx, row, badge)
	}
	release, ok := n.hosts.acquire(ctx, sub.Endpoint)
	if !ok {
		return nil, jobs.Postpone(hostRetry)
	}
	defer release()
	sent := n.send(ctx, sub, message, db.TagForKey(db.NotificationKey(row)), urgencyFor(row.Event), pushTTL)
	var perr *PushError
	switch {
	case sent != nil && !errors.As(sent, &perr):
		return nil, sent
	case perr == nil, perr.gone():
		return func(ctx context.Context, tx *db.Store) error { return n.saveResult(ctx, tx, sub, sent) }, nil
	case errors.Is(ctx.Err(), context.Canceled): // stopping, not the push service's fault
		return nil, sent
	}
	if err := n.saveResult(ctx, n.store, sub, sent); err != nil {
		n.log.Warn("record push error", "subscription", sub.ID, "err", err)
	}
	// The job keeps no endpoint, which the full message can name.
	cause := errors.New("push request failed")
	if perr.Status != 0 {
		cause = fmt.Errorf("push service returned %d", perr.Status)
	}
	if !perr.temporary() {
		return nil, jobs.Discard(cause)
	}
	return nil, jobs.RetryAfter(cause, perr.RetryAfter)
}

// devices are the devices an entry may go to now, by account (args.Account
// only, when set), and the entry's tier.
func (n *Notifier) devices(ctx context.Context, args pushArgs) (map[int64][]db.PushSubscription, Tier, error) {
	if ok, err := n.liveReadable(ctx, args.Live); err != nil || !ok {
		return nil, "", err
	}
	subs, err := n.store.ListPushSubscriptions(ctx)
	if err != nil {
		return nil, "", err
	}
	var tier Tier
	accounts := map[int64][]db.PushSubscription{}
	for _, sub := range subs {
		if args.Account != 0 && sub.UserID != args.Account || args.Live != nil && sub.UserID != args.Live.AccountID {
			continue
		}
		row, ok, err := n.deliverable(ctx, sub, args.Entry)
		if err != nil {
			return nil, "", err
		}
		if ok {
			tier = TierFor(row.Event)
			accounts[sub.UserID] = append(accounts[sub.UserID], sub)
		}
	}
	return accounts, tier, nil
}

// deliverable returns entry id while it may go to sub and still says
// something new: unread, not replaced by a newer entry of the same
// notification, and still true. On a shared server only a device bound to the
// entry's team qualifies, and only while its account is an active member that
// sees the entry (#903).
func (n *Notifier) deliverable(ctx context.Context, sub db.PushSubscription, id int64) (db.Notification, bool, error) {
	row, err := n.store.NotificationForPush(ctx, sub, id, n.SharedAccess)
	if errors.Is(err, db.ErrNotFound) {
		return row, false, nil
	}
	if err != nil {
		return row, false, err
	}
	ok, err := n.applies(ctx, row)
	return row, ok, err
}

// applies: the state the event reports still holds. Other events report
// things that stay true.
func (n *Notifier) applies(ctx context.Context, row db.Notification) (bool, error) {
	if IsReview(row) {
		return n.ReviewPending(row), nil
	}
	if row.CurrentState == nil {
		return true, nil
	}
	switch state := *row.CurrentState; row.Event {
	case db.EventNeedsInput:
		if state == db.StateNeedsInput || row.ExternalSessionID == nil {
			return state == db.StateNeedsInput, nil
		}
		// A follow-up in a task's session waits for input while the task
		// keeps its state (ADR 0030).
		o, err := n.store.Observation(ctx, db.SessionRef{ConnectionID: row.ConnectionID, ExternalSessionID: *row.ExternalSessionID})
		if errors.Is(err, db.ErrNotFound) {
			return false, nil
		}
		return err == nil && o.State == string(db.StateNeedsInput), err
	case db.EventFailed:
		return state == db.StateFailed, nil
	case db.EventReady:
		return state == db.StateBacklog, nil
	}
	return true, nil
}

// liveReadable: a session-private entry goes out only while its recipient may
// read the session live (#900).
func (n *Notifier) liveReadable(ctx context.Context, live *db.LiveRecipient) (bool, error) {
	if live == nil {
		return true, nil
	}
	return n.store.LiveRecipientReadable(ctx, *live)
}

// presence reports user's active clients; none without a tracker.
func (n *Notifier) presence(user int64) (bool, map[string]bool) {
	if n.Presence == nil {
		return false, nil
	}
	return n.Presence.Active(user)
}

// hostSlots bounds the requests in flight per push service host.
type hostSlots struct {
	mu    sync.Mutex
	hosts map[string]chan struct{}
}

// acquire takes a slot for endpoint's host, waiting up to hostWait.
func (h *hostSlots) acquire(ctx context.Context, endpoint string) (release func(), ok bool) {
	host := ""
	if u, err := url.Parse(endpoint); err == nil {
		host = u.Host
	}
	h.mu.Lock()
	if h.hosts == nil {
		h.hosts = map[string]chan struct{}{}
	}
	slots, ok := h.hosts[host]
	if !ok {
		slots = make(chan struct{}, hostLimit)
		h.hosts[host] = slots
	}
	h.mu.Unlock()
	timer := time.NewTimer(hostWait)
	defer timer.Stop()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, true
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil, false
}
