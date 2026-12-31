package workerchan

import (
	"regexp"
	"strings"
	"time"
)

// Worker updates (docs/adr/0015-worker-updates.md): the worker reports its
// build in ready; the main server sends KindWorkerUpdate with an exact
// target, and the worker installs it in a process outside its service.

// KindWorkerUpdate (main -> worker) asks the worker to install
// UpdateRequest.To. The worker answers UpdateAccepted once the detached
// update started; the outcome arrives in a later ready's Build.LastUpdate.
const KindWorkerUpdate = "worker.update"

// Worker update error codes.
const (
	// CodeUpdateUnavailable: this worker cannot update itself
	// (Build.Reason says why).
	CodeUpdateUnavailable = "update_unavailable"
	// CodeUpdateRunning: an update is already running on the worker.
	CodeUpdateRunning = "update_running"
	// CodeInvalidTarget: the target is not a version or commit of the
	// worker's channel.
	CodeInvalidTarget = "invalid_update_target"
)

// Release channels.
const (
	ChannelStable = "stable"
	ChannelDev    = "dev"
)

var (
	stableVersionRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	commitRe        = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// ChannelOf is the release channel of a build version: stable for a
// release (X.Y.Z), else dev (developer builds, unstamped builds).
func ChannelOf(version string) string {
	if stableVersionRe.MatchString(version) {
		return ChannelStable
	}
	return ChannelDev
}

// ValidTarget reports whether to is an update target on channel: X.Y.Z on
// stable, a full 40-hex commit on dev.
func ValidTarget(channel, to string) bool {
	switch channel {
	case ChannelStable:
		return stableVersionRe.MatchString(to)
	case ChannelDev:
		return commitRe.MatchString(to)
	}
	return false
}

// Build is the worker's build and whether it can update itself, in ready.
type Build struct {
	Identity string `json:"identity"`
	Version  string `json:"version"`
	// Commit is the full commit ("" unknown; "-dirty" suffix for a
	// modified tree).
	Commit string `json:"commit"`
	// Channel is stable or dev: the install record's, else ChannelOf.
	Channel string `json:"channel"`
	// Mode is worker for dedicated installs, headless or desktop for
	// legacy installs, and empty for unmanaged binaries.
	Mode string `json:"mode"`
	// Updatable: the worker accepts KindWorkerUpdate. Reason says why not.
	Updatable bool   `json:"updatable"`
	Reason    string `json:"reason,omitempty"`
	// Blocker is Reason with its fix (nil when Updatable, and from older
	// workers).
	Blocker *Blocker `json:"blocker,omitempty"`
	// LastUpdate is the latest update this worker ran (nil: none).
	LastUpdate *UpdateRecord `json:"lastUpdate,omitempty"`
}

// Blocker is what stops a worker update and how the user fixes it.
type Blocker struct {
	// Summary is a few words that read on after "can't update: ".
	Summary string `json:"summary"`
	Message string `json:"message"`
	Fix     string `json:"fix,omitempty"`
	// Command is what to run on the machine, when the fix is one command.
	Command string `json:"command,omitempty"`
	// Log: nothing explains the problem but the run's log.
	Log bool `json:"log,omitempty"`
}

// NewBlocker is a Blocker whose fix may end in one `command`.
func NewBlocker(summary, message, fix string) *Blocker {
	b := &Blocker{Summary: summary, Message: message, Fix: fix}
	if rest, ok := strings.CutSuffix(strings.TrimSuffix(fix, "."), "`"); ok && strings.Count(rest, "`") == 1 {
		text, command, _ := strings.Cut(rest, "`")
		b.Fix, b.Command = strings.TrimSpace(text), command
	}
	return b
}

// Block makes b not updatable because of why.
func (b *Build) Block(why *Blocker) {
	b.Updatable, b.Reason, b.Blocker = false, why.Message, why
}

// MigrationReason explains why an older combined install cannot self-update.
// Its updater would fetch the server or desktop build and lose the worker.
func (b Build) MigrationReason() string {
	if b.Mode != "desktop" && b.Mode != "headless" {
		return ""
	}
	installer := "install-worker.sh"
	if b.Channel == ChannelDev {
		installer = "install-dev.sh --worker"
	}
	return "On the worker, uninstall the old Stage without leaving, install Stage Worker with " + installer + " and restart the worker. Your pairing is kept."
}

// Update states.
const (
	UpdateRunning    = "running"
	UpdateSucceeded  = "succeeded"
	UpdateFailed     = "failed"
	UpdateRolledBack = "rolled_back"
)

// UpdateRecord is one update run (update.json in the worker dir).
type UpdateRecord struct {
	Target     string     `json:"target"`
	Channel    string     `json:"channel"`
	State      string     `json:"state"`
	Check      bool       `json:"check,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// Exit is the installer's exit code once finished.
	Exit    int    `json:"exit"`
	Message string `json:"message,omitempty"`
	// Fix is the installer's fix for a failed run ("" none known).
	Fix     string `json:"fix,omitempty"`
	LogTail string `json:"logTail,omitempty"`
	// PID is the updating process while running.
	PID int `json:"pid,omitempty"`
}

// UpdateRequest is KindWorkerUpdate's body.
type UpdateRequest struct {
	// To is X.Y.Z (stable) or a 40-hex commit (dev).
	To string `json:"to"`
	// Check runs the checks before a dev build (install-dev.sh --check).
	Check bool `json:"check,omitempty"`
}

// UpdateAccepted is KindWorkerUpdate's result.
type UpdateAccepted struct {
	Target string `json:"target"`
}
