package execution

import (
	"errors"
	"fmt"
	"strings"
)

// Op names an operation a harness declares in Capabilities.Operations, with
// its availability (and, when unavailable, why). Product code gates on
// these, never on a harness name (docs/execution.md).
type Op string

// Operations.
const (
	OpLaunch        Op = "launch"        // start a session for a task
	OpStop          Op = "stop"          // stop a session
	OpReply         Op = "reply"         // read the session's final reply
	OpAttention     Op = "attention"     // list sessions waiting for their user
	OpImages        Op = "images"        // launch with image attachments
	OpRespond       Op = "respond"       // list and answer pending requests (Interactive)
	OpSend          Op = "send"          // start a new turn with a message (Interactive)
	OpSteer         Op = "steer"         // inject a message into the current turn (Interactive)
	OpQueue         Op = "queue"         // queue a message for the next turn (Interactive)
	OpQueueManage   Op = "queueManage"   // manage the harness's native queue (QueueManager)
	OpQueueEdit     Op = "queueEdit"     // replace a queued message's text (QueueEditor)
	OpQueueReorder  Op = "queueReorder"  // move a queued message within the native queue (QueueReorderer)
	OpActivity      Op = "activity"      // read recent session activity (ActivityReader)
	OpSessionRename Op = "sessionRename" // rename a Stage-launched session after its task's title (SessionNamer)
	OpWorkspaceAdd  Op = "workspaceAdd"  // add a workspace through a declared source (WorkspaceAdder)
	// OpDirectoryBrowse lists folders on the harness's host for a path
	// field (DirectoryBrowser). People only: agents type paths.
	OpDirectoryBrowse Op = "directoryBrowse"
	// OpSessionList lists the harness's active sessions, Stage's or not
	// (SessionLister). People only.
	OpSessionList Op = "sessionList"
)

// Ops are every operation, in a fixed order.
var Ops = []Op{OpLaunch, OpStop, OpReply, OpAttention, OpImages, OpRespond, OpSend, OpSteer, OpQueue, OpQueueManage, OpQueueEdit, OpQueueReorder, OpActivity, OpSessionRename, OpWorkspaceAdd, OpDirectoryBrowse, OpSessionList}

// SessionOps are the operations a session's observation may narrow
// (Observation.Operations): message delivery.
var SessionOps = []Op{OpSend, OpSteer, OpQueue}

// sessionOpReason replaces a blank reason on a session's unavailable
// operation.
const sessionOpReason = "The harness can't take this message for this session now."

// SessionOperations is a session's reported availability of SessionOps,
// with a reason on each unavailable one; operations outside SessionOps
// are dropped (nil when none is left).
func SessionOperations(states map[Op]Availability) map[Op]Availability {
	var out map[Op]Availability
	for _, op := range SessionOps {
		a, ok := states[op]
		if !ok {
			continue
		}
		if !a.Available && strings.TrimSpace(a.Reason) == "" {
			a.Reason = sessionOpReason
		}
		if out == nil {
			out = make(map[Op]Availability)
		}
		out[op] = a
	}
	return out
}

// DeclaresOperations reports an operation c leaves out, or one unavailable
// without a reason. Every adapter declares them all (its contract tests).
func (f Capabilities) DeclaresOperations() error {
	var errs []error
	for _, op := range Ops {
		a, ok := f.Operations[op]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("operation %s is not declared", op))
		case !a.Available && strings.TrimSpace(a.Reason) == "":
			errs = append(errs, fmt.Errorf("operation %s is unavailable without a reason", op))
		}
	}
	return errors.Join(errs...)
}
