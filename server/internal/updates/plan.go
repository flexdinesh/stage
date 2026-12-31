package updates

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// retryDelays are the waits before each automatic retry of a failure that
// tends to pass by itself.
var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour}

// reconnectRetry is how old a failure must be for a new worker connection to
// try its target again.
const reconnectRetry = time.Hour

// Retry is the next automatic try of a failed update.
type Retry struct {
	At time.Time `json:"at"`
	// Attempt of Attempts is the coming try, counting the first one.
	Attempt  int `json:"attempt"`
	Attempts int `json:"attempts"`
}

// Outlook is why a behind worker is not on its target and what happens
// next: with Retry Stage tries again by itself, without it the user has to
// act.
type Outlook struct {
	Problem *workerchan.Blocker
	Retry   *Retry
}

// progress is what this process did about one machine's target.
type progress struct {
	target string
	// sent: auto sent target and no failure of that run is reported yet.
	sent bool
	// failed is when the last counted failed run started, seen when this
	// process first saw it, and session the connection it was seen on.
	failed  time.Time
	seen    time.Time
	session string
	// retries are the automatic retries sent.
	retries int
	// unable: the worker could not update itself when last assessed.
	unable bool
	// stop ends the pending retry timer.
	stop func()
}

// step is what Reconcile does now.
type step struct {
	Outlook
	send bool
	// retry: send counts as an automatic retry.
	retry bool
}

// failureKind is how a failed run is treated.
type failureKind int

const (
	kindTransient failureKind = iota // may pass by itself
	kindBlocked                      // the user has to fix something
	kindBadBuild                     // the target does not start here
	kindUnknown
)

func (k failureKind) retries() int {
	switch k {
	case kindTransient:
		return len(retryDelays)
	case kindUnknown:
		return 1
	}
	return 0
}

// Outlook reads b's update under policy for the API.
func (s *Service) Outlook(machineID int64, b *workerchan.Build, a Assessment, policy string) Outlook {
	if b == nil || a.Status != StatusBehind || a.Target == "" {
		return Outlook{}
	}
	_, session := s.o.Hub.Advertisement(machineID)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.next(machineID, session, b, a.Target, policy == PolicyAuto).Outlook
}

// next is what to do about machineID's worker b, which is behind target.
// The caller holds s.mu.
func (s *Service) next(machineID int64, session string, b *workerchan.Build, target string, auto bool) step {
	p := s.progress[machineID]
	if p == nil || p.target != target {
		if p != nil {
			p.cancel()
		}
		p = &progress{target: target}
		s.progress[machineID] = p
	}
	last := s.lastUpdate(machineID, b.LastUpdate)
	if last != nil && last.State == workerchan.UpdateRunning {
		return step{}
	}
	if !b.Updatable {
		p.unable = true
		why := b.Blocker
		if why == nil {
			why = workerchan.NewBlocker("the worker cannot update itself", b.Reason, "")
		}
		return step{Outlook: Outlook{Problem: why}}
	}
	if p.unable && auto && (last == nil || last.Target != target || last.State != workerchan.UpdateRolledBack) {
		// What stopped it is fixed.
		return step{send: true}
	}
	if last == nil || last.Target != target || last.State != workerchan.UpdateFailed && last.State != workerchan.UpdateRolledBack {
		return step{send: auto && !p.sent}
	}
	now := s.o.Now()
	if !last.StartedAt.Equal(p.failed) || p.seen.IsZero() {
		p.failed, p.seen, p.session, p.sent = last.StartedAt, now, session, false
	}
	kind, why := failure(last, b, s.cli(machineID, b))
	out := step{Outlook: Outlook{Problem: why}}
	switch {
	case !auto:
	case p.sent && p.session == session:
		// The retry was sent; its result comes in a later ready.
		return step{}
	case p.retries < kind.retries():
		at := p.seen.Add(retryDelays[p.retries])
		out.Retry = &Retry{At: at.UTC(), Attempt: p.retries + 2, Attempts: kind.retries() + 1}
		out.send, out.retry = !now.Before(at), true
	case (kind == kindTransient || kind == kindBlocked) && p.session != session && now.Sub(p.seen) >= reconnectRetry:
		out.send = true
	}
	return out
}

func (p *progress) cancel() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

// failure explains a failed run by the installer's exit code
// (docs/install.md "Exit codes").
func failure(r *workerchan.UpdateRecord, b *workerchan.Build, cli string) (failureKind, *workerchan.Blocker) {
	target, current := shortTarget(r.Target), b.Version
	if b.Channel == workerchan.ChannelDev && len(b.Commit) == 40 {
		current = shortTarget(b.Commit)
	}
	message, fix := capital(r.Message), capital(r.Fix)
	if message != "" && !strings.ContainsAny(message[len(message)-1:], ".!?") {
		message += "."
	}
	switch {
	case r.State == workerchan.UpdateRolledBack:
		return kindBadBuild, workerchan.NewBlocker(target+" didn't start",
			"This machine is back on "+current+" and running normally. Stage won't try "+target+" again on its own, but will install the next version. The log says why it stopped.", "")
	case r.Exit == 0:
		return kindTransient, workerchan.NewBlocker("the update was interrupted",
			"The update ended without a result. The machine may have restarted or gone to sleep.", "")
	case r.Exit == install.CodeBusy:
		return kindTransient, workerchan.NewBlocker("another install is running",
			"Another Stage install or update is running on this machine.", cmp.Or(fix, "Wait for it to finish"))
	case r.Exit == install.CodeNetwork:
		return kindTransient, workerchan.NewBlocker("couldn't download from GitHub", withReason(message, "The machine could not download the update."),
			cmp.Or(fix, "Check that this machine can reach GitHub"))
	case r.Exit == install.CodeVerify:
		return kindTransient, workerchan.NewBlocker("the download was damaged", withReason(message, "The downloaded release failed its checks."), fix)
	case r.Exit == install.CodeNotRolled:
		return kindBlocked, workerchan.NewBlocker(target+" didn't start", withReason(message, "The new version did not start and the previous one could not be restored."), fix)
	case r.Exit == install.CodeUnsupported || r.Exit == install.CodeUsage || r.Fix != "":
		return kindBlocked, workerchan.NewBlocker(blockedSummary(r.Message), withReason(message, "The installer refused to update this machine."), fix)
	}
	why := workerchan.NewBlocker("unknown error",
		"The update stopped with an error Stage doesn't recognise. This machine still runs "+current+". The end of the log usually says why.",
		"To see all of it, run the update in a terminal there `"+cli+" worker update`")
	why.Log = true
	return kindUnknown, why
}

// blockedSummary names what message says stopped the installer.
func blockedSummary(message string) string {
	m := strings.ToLower(message)
	tool, _, required := strings.Cut(m, " is required")
	switch {
	case strings.Contains(m, "disk"), strings.Contains(m, "no space left"):
		return "not enough disk space"
	case strings.Contains(m, "permission denied"):
		return "no permission to write"
	case required && !strings.Contains(tool, " "):
		return tool + " is missing"
	}
	return "the installer needs your help"
}

// withReason is message, or fallback when a worker sent only an exit code.
func withReason(message, fallback string) string {
	if message == "" || strings.HasPrefix(message, "The update exited ") {
		return fallback
	}
	return message
}

// capital is s starting with a capital letter.
func capital(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// shortTarget is a target as people read it: a version, or the start of a
// commit.
func shortTarget(to string) string {
	if len(to) == 40 {
		return to[:7]
	}
	return to
}

// cli is the Stage CLI's name on machineID.
func (s *Service) cli(machineID int64, b *workerchan.Build) string {
	if h, ok := s.o.Hub.(interface{ CLI(int64) string }); ok {
		if name := h.CLI(machineID); name != "" {
			return name
		}
	}
	if b.Identity != "" {
		return b.Identity
	}
	return "stage"
}

// Reconcile brings machineID's worker to its target when its policy is
// auto: it sends the update once per target, tries again when a failure may
// pass by itself (retryDelays), and tells the user through Options.Alert
// when only they can fix it.
func (s *Service) Reconcile(ctx context.Context, machineID int64) {
	if s.o.Hub == nil || s.o.Policy == nil {
		return
	}
	ready, session := s.o.Hub.Advertisement(machineID)
	if ready == nil || ready.Build == nil {
		return
	}
	policy, err := s.o.Policy(ctx, machineID)
	if err != nil || policy != PolicyAuto {
		s.mu.Lock()
		if p := s.progress[machineID]; p != nil {
			p.cancel()
		}
		s.mu.Unlock()
		return
	}
	b := ready.Build
	a := s.Assess(ctx, b)
	log := s.o.Logger.With("machine", machineID, "target", a.Target)
	if a.Status == StatusUpToDate {
		s.mu.Lock()
		if p := s.progress[machineID]; p != nil {
			p.cancel()
			delete(s.progress, machineID)
		}
		s.mu.Unlock()
		s.alert(ctx, machineID, "", nil)
		return
	}
	if a.Status != StatusBehind || a.Target == "" {
		return
	}
	s.mu.Lock()
	next := s.next(machineID, session, b, a.Target, true)
	p := s.progress[machineID]
	was := *p
	p.cancel()
	switch {
	case next.send:
		p.sent, p.unable, p.session = true, false, session
		if next.retry {
			p.retries++
		}
	case next.Retry != nil:
		p.stop = s.o.After(next.Retry.At.Sub(s.o.Now()), func() { s.Reconcile(context.WithoutCancel(ctx), machineID) })
	}
	s.mu.Unlock()
	if !next.send {
		if next.Problem != nil && next.Retry == nil {
			s.alert(ctx, machineID, a.Target, next.Problem)
		}
		return
	}
	err = s.Send(ctx, machineID, workerchan.UpdateRequest{To: a.Target})
	switch {
	case err == nil:
		log.Info("worker auto update started", "retry", next.retry)
	case errors.Is(err, workerchan.ErrOffline), errors.Is(err, workerchan.ErrNegotiating):
		// Not sent: the next ready tries again.
		s.mu.Lock()
		if s.progress[machineID] == p {
			p.sent, p.unable, p.session, p.retries = was.sent, was.unable, was.session, was.retries
		}
		s.mu.Unlock()
	default:
		log.Warn("worker auto update", "err", err)
	}
}

func (s *Service) alert(ctx context.Context, machineID int64, target string, why *workerchan.Blocker) {
	if s.o.Alert == nil {
		return
	}
	if err := s.o.Alert(ctx, machineID, target, why); err != nil {
		s.o.Logger.Warn("worker update alert", "machine", machineID, "err", err)
	}
}
