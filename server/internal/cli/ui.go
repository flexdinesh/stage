package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/colorprofile"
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

// WarnStderr prints Warn's line on stderr, clear of --json output.
func (e Env) WarnStderr(format string, a ...any) { Warn(e.stderr(), format, a...) }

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
	head := CmdText("Next:")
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
