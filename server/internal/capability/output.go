package capability

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"charm.land/lipgloss/v2"
)

// Human output style (gh-style): a colored state glyph leads an outcome or a
// status heading, labels are dim, commands bold. Hue marks state only.
// Printers always emit ANSI; the CLI strips it for pipes, NO_COLOR and
// TERM=dumb, so every reader gets the same layout.

var (
	okStyle   = lipgloss.NewStyle().Foreground(lipgloss.Green)
	warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	badStyle  = lipgloss.NewStyle().Foreground(lipgloss.Red)
	dimStyle  = lipgloss.NewStyle().Faint(true)
	boldStyle = lipgloss.NewStyle().Bold(true)
)

// Tone is a state's color: ok, warn or bad.
type Tone int

const (
	ToneOK Tone = iota
	ToneWarn
	ToneBad
)

func (t Tone) style() lipgloss.Style {
	switch t {
	case ToneWarn:
		return warnStyle
	case ToneBad:
		return badStyle
	}
	return okStyle
}

// glyph is the tone's colored mark: ✓, ! or ✗.
func (t Tone) glyph() string {
	switch t {
	case ToneWarn:
		return t.style().Render("!")
	case ToneBad:
		return t.style().Render("✗")
	}
	return t.style().Render("✓")
}

// Paint colors s in the tone.
func (t Tone) Paint(s string) string { return t.style().Render(s) }

// Line prints "<glyph> msg".
func Line(w io.Writer, t Tone, format string, a ...any) {
	fmt.Fprintf(w, "%s %s\n", t.glyph(), fmt.Sprintf(format, a...))
}

// StateTone is a state word's tone: live states are ok, transitional or
// unset ones warn, broken ones bad.
func StateTone(state string) Tone {
	switch state {
	case "online", "connected", "ready", "running", "active", "paired", "ok":
		return ToneOK
	case "offline", "revoked", "failed", "error", "unreachable", "unavailable", "rejected", "disconnected":
		return ToneBad
	}
	return ToneWarn
}

// Success prints "✓ msg".
func Success(w io.Writer, format string, a ...any) { Line(w, ToneOK, format, a...) }

// Warn prints "! msg" (a warning or a note that needs attention).
func Warn(w io.Writer, format string, a ...any) { Line(w, ToneWarn, format, a...) }

// Bold is a command to run or a heading.
func Bold(s string) string { return boldStyle.Render(s) }

// Dim is secondary text.
func Dim(s string) string { return dimStyle.Render(s) }

// kvWidth is the label column of a status block.
const kvWidth = 11

// KV prints an indented status row: a dim label padded to kvWidth, then value.
func KV(w io.Writer, label, format string, a ...any) { KVPad(w, kvWidth, label, format, a...) }

// KVPad is KV with a label column of width.
func KVPad(w io.Writer, width int, label, format string, a ...any) {
	pad := max(width-len(label), 0)
	fmt.Fprintf(w, "  %s%s %s\n", Dim(label), strings.Repeat(" ", pad), fmt.Sprintf(format, a...))
}

// Table prints rows of tab-separated cells under header, aligned.
func Table(w io.Writer, header string, rows func(tw io.Writer)) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	rows(tw)
	_ = tw.Flush()
}

// OrDash is s, or "-" when there is none.
func OrDash(s *string) string {
	if s == nil || *s == "" {
		return "-"
	}
	return *s
}

// Time is t in local time, or "-".
func Time(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// PrintStageLink prints the link that opens a record in Stage.
func PrintStageLink(w io.Writer, link string) {
	if link != "" {
		fmt.Fprintf(w, "  %s\n", link)
	}
}
