package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Agent messages are agent_message notifications (docs/reference/notify.md).
const (
	// messageMax bounds a message in characters.
	messageMax = 500
	// requestIDMax bounds a message's requestId in bytes.
	requestIDMax = 200
)

// messageLimits bound a task's agent messages, counted from the stored
// entries. Largest window last.
var messageLimits = []struct {
	max    int
	window time.Duration
	per    string
}{{3, 10 * time.Minute, "10 minutes"}, {20, 24 * time.Hour, "24 hours"}}

// RateLimitedError: too many requests (429); RetryAfter says when the next
// one fits.
type RateLimitedError struct {
	Msg        string
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string { return e.Msg }

// MessageText is text as the user reads it: one line of plain text. Whitespace,
// line breaks included, becomes single spaces. Control characters and the ones
// that reorder text are refused.
func MessageText(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" || !utf8.ValidString(text) || utf8.RuneCountInString(text) > messageMax {
		return "", Invalid("text: nonempty UTF-8, at most %d characters", messageMax)
	}
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) {
		return "", Invalid("text must not contain control or text direction characters")
	}
	return text, nil
}

// AdmitAgentMessage decides, in the unit of work that records it, whether the
// caller may tell the user text about task id. It returns false for a retry of
// a stored requestID. Only the session of the task's current run or its open
// claim's holder may (409 otherwise), within messageLimits.
func (s *Store) AdmitAgentMessage(ctx context.Context, id int64, text, requestID string) (bool, error) {
	if strings.TrimSpace(requestID) == "" {
		return false, Invalid("requestId is required")
	}
	if !utf8.ValidString(requestID) || len(requestID) > requestIDMax || strings.ContainsFunc(requestID, unicode.IsControl) {
		return false, Invalid("requestId: UTF-8 without control characters, at most %d bytes", requestIDMax)
	}
	return write(ctx, s, func(tx store.Tx) (bool, error) {
		if err := guardWork(ctx, tx, WorkTask, id); err != nil {
			return false, err
		}
		// Messages of one task serialize, so a racing retry sees the first
		// and the count holds.
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return false, err
		}
		if sent, err := tx.Notifications().AgentMessage(ctx, id, requestID); err == nil {
			if sent != text {
				return false, Conflict("requestId already used with different content")
			}
			return false, nil
		} else if !errors.Is(err, ErrNotFound) {
			return false, err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return false, err
		}
		if ok, err := worksOn(ctx, tx, t); err != nil {
			return false, err
		} else if !ok {
			return false, &ConflictError{Code: "session_unavailable", Msg: fmt.Sprintf("Only the session of task #%d's current run or the holder of its claim can notify the user about it.", id)}
		}
		if err := messageRoom(ctx, tx, id, time.Now()); err != nil {
			return false, err
		}
		return true, tx.AgentClaims().Touch(ctx, id)
	})
}

// worksOn: the caller holds t's open claim or, with none, is the session of
// its current run.
func worksOn(ctx context.Context, tx store.Tx, t Task) (bool, error) {
	caller := CallerRef(ctx)
	claim, err := tx.AgentClaims().Open(ctx, t.ID)
	if errors.Is(err, ErrNotFound) {
		return selfReport(t, caller), nil
	}
	if err != nil {
		return false, err
	}
	sid, err := callerSessionID(ctx, tx, caller)
	return err == nil && isClaimant(ctx, claim, sid, Reporter{}), err
}

func messageRoom(ctx context.Context, tx store.Tx, id int64, now time.Time) error {
	sent, err := tx.Notifications().AgentMessageTimes(ctx, id, now.Add(-messageLimits[len(messageLimits)-1].window))
	if err != nil {
		return err
	}
	var limited *RateLimitedError
	for _, l := range messageLimits {
		if len(sent) < l.max {
			continue
		}
		// The window has room again once the oldest of the last max leaves it.
		wait := sent[len(sent)-l.max].Add(l.window).Sub(now)
		if wait > 0 && (limited == nil || wait > limited.RetryAfter) {
			limited = &RateLimitedError{RetryAfter: wait, Msg: fmt.Sprintf(
				"Task #%d reached its limit of %d messages to the user in %s. Nothing was sent. Put progress in the journal.", id, l.max, l.per)}
		}
	}
	if limited != nil {
		return limited
	}
	return nil
}

// AgentMessageStored: task id has a message of requestID. False right after
// its admission: the user turned agent messages off.
func (s *Store) AgentMessageStored(ctx context.Context, id int64, requestID string) (bool, error) {
	return read(ctx, s, func(tx store.Tx) (bool, error) {
		_, err := tx.Notifications().AgentMessage(ctx, id, requestID)
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		return err == nil, err
	})
}
