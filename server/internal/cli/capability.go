package cli

import (
	"io"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capabilities"
	"github.com/flexdinesh/stage/server/internal/capability"
)

// shortcuts are older top-level commands and the capability verb each runs.
var shortcuts = map[string][]string{
	"capacity":   {"machine", "capacity"},
	"models":     {"harness", "models"},
	"action":     {"harness", "action"},
	"workspace":  {"project", "workspace"},
	"workspaces": {"project", "workspace"},
}

// expandShortcut is args with a shortcut in full.
func expandShortcut(args []string) []string {
	if len(args) > 0 && shortcuts[args[0]] != nil {
		return slices.Concat(shortcuts[args[0]], args[1:])
	}
	return args
}

// administered are the capabilities whose command also administers this
// server's machines and harness connections: a person's work, not the
// capability's (ADR 0049).
var administered = []string{"machine", "harness"}

// capabilityOf is the capability that runs args: all of its command, or of an
// administered one the verbs it declares (ls and get are list and show). The
// product's own command takes the rest.
func capabilityOf(args []string) (capability.Capability, bool) {
	if len(args) == 0 {
		return capability.Capability{}, false
	}
	c, ok := capabilities.Command(args[0])
	if !ok || !slices.Contains(administered, c.Name) {
		return c, ok
	}
	v, _ := capability.Verb(args[1:], "list")
	switch v {
	case "ls":
		v = "list"
	case "get":
		v = "show"
	}
	return c, slices.ContainsFunc(c.Operations, func(op capability.Operation) bool {
		first, _, _ := strings.Cut(op.Verb, " ")
		return first == v
	})
}

// The names commands outside a capability use for what capabilities share.

// ExitError ends a command with code after it printed its own output.
type ExitError = capability.ExitError

// UsageError prints usage and exits 2.
type UsageError = capability.UsageError

// Tone is a state's color: ok, warn or bad.
type Tone = capability.Tone

const (
	ToneOK   = capability.ToneOK
	ToneWarn = capability.ToneWarn
	ToneBad  = capability.ToneBad
)

var (
	verb           = capability.Verb
	parseID        = capability.ParseID
	parseIDs       = capability.ParseIDs
	csv            = capability.CSV
	table          = capability.Table
	orDash         = capability.OrDash
	ts             = capability.Time
	printStageLink = capability.PrintStageLink
	kvPad          = capability.KVPad

	printTask        = capability.PrintTask
	printWorkDetails = capability.PrintWorkDetails
	printQuestion    = capability.PrintQuestion
	needLabels       = capability.NeedLabels
)

// Usagef reports an invalid command or flag.
func Usagef(format string, a ...any) error { return capability.Usagef(format, a...) }

func missingf(format string, a ...any) error { return capability.Missingf(format, a...) }

// Line prints "<glyph> msg".
func Line(w io.Writer, t Tone, format string, a ...any) { capability.Line(w, t, format, a...) }

// Success prints "✓ msg".
func Success(w io.Writer, format string, a ...any) { capability.Success(w, format, a...) }

// Warn prints "! msg" (a warning or a note that needs attention).
func Warn(w io.Writer, format string, a ...any) { capability.Warn(w, format, a...) }

// CmdText is a command to run, in bold.
func CmdText(s string) string { return capability.Bold(s) }

// Dim is secondary text.
func Dim(s string) string { return capability.Dim(s) }

// KV prints an indented status row: a dim label, then its value.
func KV(w io.Writer, label, format string, a ...any) { capability.KV(w, label, format, a...) }

// StateTone is a state word's tone.
func StateTone(state string) Tone { return capability.StateTone(state) }
