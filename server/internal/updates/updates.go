// Package updates decides whether each worker is behind the main server's
// build and, under a machine's auto policy, asks the worker to update
// (docs/adr/0015-worker-updates.md). Workers track main: a dev worker
// main's commit, a stable worker main's version (or, under a dev main, the
// newest release that main's commit contains). Nothing polls: main's
// build is fixed for the process, and each worker is assessed when it
// becomes ready, when its policy changes and when it is read.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Statuses of a worker against its target.
const (
	StatusUpToDate    = "up_to_date"
	StatusBehind      = "behind"
	StatusAhead       = "ahead"
	StatusDiverged    = "diverged"
	StatusUnsupported = "unsupported"
	StatusUnknown     = "unknown"
)

// Policies (db.UpdatePolicy*).
const (
	PolicyOff    = "off"
	PolicyNotify = "notify"
	PolicyAuto   = "auto"
)

// GitHub is what assessment reads from the repository (install.GitHub).
type GitHub interface {
	// Compare is head relative to base (install.Compare*).
	Compare(ctx context.Context, base, head string) (string, error)
	// StableReleases lists stable versions, newest first.
	StableReleases(ctx context.Context) ([]string, error)
}

// Hub is the worker channel (workerchan.Hub).
type Hub interface {
	Advertisement(machineID int64) (*workerchan.Ready, string)
	CallRequiringKind(ctx context.Context, machineID int64, kind, requiredKind string, body any, timeout time.Duration) (json.RawMessage, error)
	OnReady(fn func(machineID int64))
}

// Build is the main server's build.
type Build struct {
	Version string
	// Commit is the full commit ("" when unstamped; "-dirty" when built
	// from a modified tree).
	Commit string
}

// Assessment is one worker against the main server's build.
type Assessment struct {
	Status string
	// Target is the version or commit the worker should run ("" unknown).
	Target string
	Reason string
}

// Options configure New.
type Options struct {
	Main   Build
	GitHub GitHub
	Hub    Hub
	// Policy reads a machine's update policy.
	Policy func(ctx context.Context, machineID int64) (string, error)
	Logger *slog.Logger
	// Now is the clock (tests).
	Now func() time.Time
}

// callTimeout bounds a worker.update call (the worker answers once its
// detached updater started).
const callTimeout = 30 * time.Second

// githubTimeout bounds one assessment's GitHub reads.
const githubTimeout = 10 * time.Second

// retryAfter is how long a failed release lookup is remembered.
const retryAfter = 5 * time.Minute

// Service assesses workers and runs auto updates.
type Service struct {
	o Options

	mu sync.Mutex
	// stable is the stable target under a dev main once resolved.
	stable       string
	stableErr    error
	stableFailed time.Time
	// compares caches commit comparisons by base and head.
	compares map[[2]string]string
	// sent is the target auto sent each machine in this process.
	sent map[int64]string
	// started are updates workers accepted and have not reported yet.
	started map[int64]startedUpdate
}

// startedUpdate is an accepted update and the last run its worker reported
// before it.
type startedUpdate struct {
	run    workerchan.UpdateRecord
	before *workerchan.UpdateRecord
}

// reportGrace bounds how long an accepted update reads as running without
// a report (a worker reports a changed run within seconds).
const reportGrace = 30 * time.Second

// New is the service; it reconciles each machine when its worker becomes
// ready.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{o: o, compares: map[[2]string]string{}, sent: map[int64]string{}, started: map[int64]startedUpdate{}}
	if o.Hub != nil {
		o.Hub.OnReady(func(id int64) { go s.Reconcile(context.Background(), id) })
	}
	return s
}

// Main is the main server's build.
func (s *Service) Main() Build { return s.o.Main }

// Assess compares a worker's build with its target (nil b: a worker that
// does not report its build).
func (s *Service) Assess(ctx context.Context, b *workerchan.Build) Assessment {
	if b == nil {
		return Assessment{Status: StatusUnsupported, Reason: "This worker does not report its build: update Stage on it by hand once."}
	}
	if reason := b.MigrationReason(); reason != "" {
		return Assessment{Status: StatusUnsupported, Reason: reason}
	}
	ctx, cancel := context.WithTimeout(ctx, githubTimeout)
	defer cancel()
	switch b.Channel {
	case workerchan.ChannelDev:
		return s.assessDev(ctx, b)
	case workerchan.ChannelStable:
		return s.assessStable(ctx, b)
	}
	return Assessment{Status: StatusUnsupported, Reason: fmt.Sprintf("Unknown release channel %q.", b.Channel)}
}

// mainCommit is main's clean commit, or the reason there is none.
func (s *Service) mainCommit() (string, string) {
	c := s.o.Main.Commit
	switch {
	case c == "":
		return "", "The main server's build has no commit stamp."
	case strings.HasSuffix(c, "-dirty"):
		return "", "The main server runs a build of uncommitted changes."
	}
	return c, ""
}

func (s *Service) assessDev(ctx context.Context, b *workerchan.Build) Assessment {
	target, why := s.mainCommit()
	if target == "" {
		return Assessment{Status: StatusUnknown, Reason: why}
	}
	a := Assessment{Target: target}
	switch {
	case b.Commit == target:
		a.Status = StatusUpToDate
		return a
	case b.Commit == "" || strings.HasSuffix(b.Commit, "-dirty"):
		a.Status, a.Reason = StatusDiverged, "This worker runs a build of uncommitted changes."
		return a
	}
	st, err := s.compare(ctx, b.Commit, target)
	if err != nil {
		a.Status, a.Reason = StatusUnknown, "Could not compare the worker's commit with the main server's on GitHub: "+err.Error()
		return a
	}
	switch st {
	case install.CompareAhead:
		a.Status = StatusBehind
	case install.CompareIdentical:
		a.Status = StatusUpToDate
	case install.CompareBehind:
		a.Status, a.Reason = StatusAhead, "This worker runs a newer commit than the main server."
	default:
		a.Status, a.Reason = StatusDiverged, "This worker's commit is not on the main server's history."
	}
	return a
}

func (s *Service) assessStable(ctx context.Context, b *workerchan.Build) Assessment {
	target, why := s.stableTarget(ctx)
	if target == "" {
		return Assessment{Status: StatusUnknown, Reason: why}
	}
	a := Assessment{Target: target}
	if workerchan.ChannelOf(b.Version) != workerchan.ChannelStable {
		a.Status, a.Reason = StatusDiverged, fmt.Sprintf("This worker runs %q, not a release.", b.Version)
		return a
	}
	switch c := install.CompareVersions(target, b.Version); {
	case c > 0:
		a.Status = StatusBehind
	case c == 0:
		a.Status = StatusUpToDate
	default:
		a.Status, a.Reason = StatusAhead, "This worker runs a newer release than the main server."
	}
	return a
}

// stableTarget is main's version on a stable main, else the newest
// stable release whose tag main's commit contains.
func (s *Service) stableTarget(ctx context.Context) (string, string) {
	if workerchan.ChannelOf(s.o.Main.Version) == workerchan.ChannelStable {
		return s.o.Main.Version, ""
	}
	commit, why := s.mainCommit()
	if commit == "" {
		return "", why
	}
	s.mu.Lock()
	if s.stable != "" {
		defer s.mu.Unlock()
		return s.stable, ""
	}
	if s.stableErr != nil && s.o.Now().Sub(s.stableFailed) < retryAfter {
		defer s.mu.Unlock()
		return "", s.stableErr.Error()
	}
	s.mu.Unlock()
	v, err := s.resolveStable(ctx, commit)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.stableErr, s.stableFailed = err, s.o.Now()
		return "", err.Error()
	}
	s.stable, s.stableErr = v, nil
	return v, ""
}

var errNoGitHub = errors.New("GitHub is not available to this server")

func (s *Service) resolveStable(ctx context.Context, commit string) (string, error) {
	if s.o.GitHub == nil {
		return "", errNoGitHub
	}
	vs, err := s.o.GitHub.StableReleases(ctx)
	if err != nil {
		return "", fmt.Errorf("Could not list releases on GitHub: %w", err)
	}
	for _, v := range vs {
		st, err := s.compare(ctx, "v"+v, commit)
		if err != nil {
			return "", fmt.Errorf("Could not compare release v%s with the main server's commit on GitHub: %w", v, err)
		}
		if st == install.CompareAhead || st == install.CompareIdentical {
			return v, nil
		}
	}
	return "", errors.New("No stable release is part of the main server's build yet.")
}

// compare is a cached GitHub comparison (only answers are cached: a
// commit's ancestry never changes).
func (s *Service) compare(ctx context.Context, base, head string) (string, error) {
	key := [2]string{base, head}
	s.mu.Lock()
	st, ok := s.compares[key]
	s.mu.Unlock()
	if ok {
		return st, nil
	}
	if s.o.GitHub == nil {
		return "", errNoGitHub
	}
	st, err := s.o.GitHub.Compare(ctx, base, head)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.compares[key] = st
	s.mu.Unlock()
	return st, nil
}

// OnMain reports whether commit is main's newest commit or an ancestor of
// it (manual dev targets).
func (s *Service) OnMain(ctx context.Context, commit string) (bool, error) {
	if s.o.GitHub == nil {
		return false, errNoGitHub
	}
	ctx, cancel := context.WithTimeout(ctx, githubTimeout)
	defer cancel()
	st, err := s.o.GitHub.Compare(ctx, commit, "main")
	if err != nil {
		return false, err
	}
	return st == install.CompareAhead || st == install.CompareIdentical, nil
}

// IsRelease reports whether v is a published stable release (manual
// stable targets).
func (s *Service) IsRelease(ctx context.Context, v string) (bool, error) {
	if s.o.GitHub == nil {
		return false, errNoGitHub
	}
	ctx, cancel := context.WithTimeout(ctx, githubTimeout)
	defer cancel()
	vs, err := s.o.GitHub.StableReleases(ctx)
	if err != nil {
		return false, err
	}
	for _, r := range vs {
		if r == v {
			return true, nil
		}
	}
	return false, nil
}

// Send asks machineID's worker to install req.To (manual and auto).
func (s *Service) Send(ctx context.Context, machineID int64, req workerchan.UpdateRequest) error {
	st := startedUpdate{run: workerchan.UpdateRecord{Target: req.To, State: workerchan.UpdateRunning, Check: req.Check}}
	if ready, _ := s.o.Hub.Advertisement(machineID); ready != nil && ready.Build != nil {
		st.run.Channel, st.before = ready.Build.Channel, ready.Build.LastUpdate
	}
	if _, err := s.o.Hub.CallRequiringKind(ctx, machineID, workerchan.KindWorkerUpdate, workerchan.KindWorkerUpdate, req, callTimeout); err != nil {
		return err
	}
	st.run.StartedAt = s.o.Now().UTC()
	s.mu.Lock()
	s.started[machineID] = st
	s.mu.Unlock()
	return nil
}

// LastUpdate is machineID's latest update run: the one its worker
// reported, or the one it just accepted and has not reported yet.
func (s *Service) LastUpdate(machineID int64, reported *workerchan.UpdateRecord) *workerchan.UpdateRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.started[machineID]
	if !ok {
		return reported
	}
	if !sameRun(st.before, reported) || s.o.Now().Sub(st.run.StartedAt) > reportGrace {
		delete(s.started, machineID)
		return reported
	}
	return &st.run
}

// sameRun reports whether a and b are one report of one run.
func sameRun(a, b *workerchan.UpdateRecord) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.StartedAt.Equal(b.StartedAt) && a.State == b.State
}

// Reconcile sends machineID's worker its target when its policy is auto,
// it is behind and can update, the target was not sent in this process
// and its last update was not a failed run of the same target.
func (s *Service) Reconcile(ctx context.Context, machineID int64) {
	if s.o.Hub == nil || s.o.Policy == nil {
		return
	}
	ready, _ := s.o.Hub.Advertisement(machineID)
	if ready == nil || ready.Build == nil {
		return
	}
	policy, err := s.o.Policy(ctx, machineID)
	if err != nil || policy != PolicyAuto {
		return
	}
	b := ready.Build
	a := s.Assess(ctx, b)
	if a.Status != StatusBehind || !b.Updatable || a.Target == "" {
		return
	}
	if last := b.LastUpdate; last != nil && last.Target == a.Target &&
		(last.State == workerchan.UpdateRunning || last.State == workerchan.UpdateFailed || last.State == workerchan.UpdateRolledBack) {
		return
	}
	s.mu.Lock()
	if s.sent[machineID] == a.Target {
		s.mu.Unlock()
		return
	}
	s.sent[machineID] = a.Target
	s.mu.Unlock()
	log := s.o.Logger.With("machine", machineID, "target", a.Target)
	err = s.Send(ctx, machineID, workerchan.UpdateRequest{To: a.Target})
	switch {
	case err == nil:
		log.Info("worker auto update started")
	case errors.Is(err, workerchan.ErrOffline), errors.Is(err, workerchan.ErrNegotiating):
		// Not sent: the next ready tries again.
		s.mu.Lock()
		delete(s.sent, machineID)
		s.mu.Unlock()
	default:
		log.Warn("worker auto update", "err", err)
	}
}
