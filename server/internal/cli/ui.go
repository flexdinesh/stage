package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Human output style (gh-style): a colored state glyph leads an outcome or a
// status heading, labels are dim, commands bold. Hue marks state only.
// Printers always emit ANSI; styled strips it for pipes, NO_COLOR and
// TERM=dumb, so every reader gets the same layout.

var (
	okStyle   = lipgloss.NewStyle().Foreground(lipgloss.Green)
	warnStyle = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	badStyle  = lipgloss.NewStyle().Foreground(lipgloss.Red)
	dimStyle  = lipgloss.NewStyle().Faint(true)
	boldStyle = lipgloss.NewStyle().Bold(true)
)

// colorEnv is what colorprofile reads to pick a profile.
var colorEnv = []string{"TERM", "COLORTERM", "CLICOLOR", "CLICOLOR_FORCE", "TTY_FORCE", "TMUX", "NO_COLOR"}

// styled wraps w for human output: ANSI passes on a color terminal (or with
// CLICOLOR_FORCE) and is stripped when w is not a terminal or TERM is dumb.
// NO_COLOR (any value, per no-color.org) drops color even over
// CLICOLOR_FORCE; a terminal keeps bold and faint.
func styled(w io.Writer, getenv func(string) string) io.Writer {
	if _, ok := w.(*colorprofile.Writer); ok {
		return w
	}
	noColor := getenv("NO_COLOR") != ""
	var env []string
	for _, k := range colorEnv {
		v := getenv(k)
		switch {
		case v == "", noColor && k == "CLICOLOR_FORCE":
			continue
		case k == "NO_COLOR":
			v = "1"
		}
		env = append(env, k+"="+v)
	}
	return &colorprofile.Writer{Forward: w, Profile: colorprofile.Detect(w, env)}
}

// stdout and stderr are the env's streams wrapped for styled human output.
func (e Env) Output() io.Writer { return styled(e.Stdout, e.Getenv) }
func (e Env) stderr() io.Writer { return styled(e.Stderr, e.Getenv) }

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

// Success prints "✓ msg".
func Success(w io.Writer, format string, a ...any) { Line(w, ToneOK, format, a...) }

// Warn prints "! msg" (a warning or a note that needs attention).
func Warn(w io.Writer, format string, a ...any) { Line(w, ToneWarn, format, a...) }

// fail prints "✗ error: msg".
func fail(w io.Writer, format string, a ...any) {
	Line(w, ToneBad, "error: %s", fmt.Sprintf(format, a...))
}

// FixLine prints the recovery under a failure or problem: "  fix: cmd".
func FixLine(w io.Writer, s string) {
	fmt.Fprintf(w, "  %s %s\n", Dim("fix:"), s)
}

// kvWidth is the label column of a status block.
const kvWidth = 11

// KV prints an indented status row: a dim label padded to kvWidth, then value.
func KV(w io.Writer, label, format string, a ...any) { kvPad(w, kvWidth, label, format, a...) }

// kvPad is kv with a label column of width.
func kvPad(w io.Writer, width int, label, format string, a ...any) {
	pad := max(width-len(label), 0)
	fmt.Fprintf(w, "  %s%s %s\n", Dim(label), strings.Repeat(" ", pad), fmt.Sprintf(format, a...))
}

// Step is one next-step command and why to run it.
type Step struct{ Cmd, Why string }

// NextSteps prints a blank line, "Next:" and the steps with aligned commands.
func NextSteps(w io.Writer, steps ...Step) { nextStepsOn(w, "", steps...) }

// nextStepsOn is nextSteps with where to run them: "Next: on the machine to add".
func nextStepsOn(w io.Writer, where string, steps ...Step) {
	width := 0
	for _, s := range steps {
		width = max(width, len(s.Cmd))
	}
	head := boldStyle.Render("Next:")
	if where != "" {
		head += " " + where
	}
	fmt.Fprintf(w, "\n%s\n", head)
	for _, s := range steps {
		if s.Why == "" {
			fmt.Fprintf(w, "  %s\n", CmdText(s.Cmd))
			continue
		}
		fmt.Fprintf(w, "  %s%s   %s\n", CmdText(s.Cmd), strings.Repeat(" ", width-len(s.Cmd)), Dim(s.Why))
	}
}

// CmdText is a command to run, in bold.
func CmdText(s string) string { return boldStyle.Render(s) }

// Dim is secondary text.
func Dim(s string) string { return dimStyle.Render(s) }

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

// inlineCmds bolds `backticked` commands and drops the backticks; an
// unbalanced backtick leaves s as is.
func inlineCmds(s string) string {
	parts := strings.Split(s, "`")
	if len(parts)%2 == 0 {
		return s
	}
	for i := 1; i < len(parts); i += 2 {
		parts[i] = CmdText(parts[i])
	}
	return strings.Join(parts, "")
}

// prose is a message from another package in sentence case, with inline
// commands bold. A message that opens with the product name or a command
// keeps its case (stage is lowercase).
func prose(s string) string {
	if !strings.HasPrefix(s, "stage") {
		if r, n := utf8.DecodeRuneInString(s); unicode.IsLower(r) {
			s = string(unicode.ToUpper(r)) + s[n:]
		}
	}
	return inlineCmds(s)
}

// unchanged prints "✓ Unchanged path", all dim: nothing to do.
func unchanged(w io.Writer, path string) {
	fmt.Fprintf(w, "%s\n", Dim("✓ Unchanged "+path))
}
