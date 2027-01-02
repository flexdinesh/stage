package cli

import (
	"io"

	"github.com/flexdinesh/stage/server/internal/capability"
)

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

	printTask        = capability.PrintTask
	printWorkDetails = capability.PrintWorkDetails
	needLabels       = capability.NeedLabels
	optionValues     = capability.OptionValues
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
