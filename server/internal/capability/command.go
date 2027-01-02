package capability

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// CLI starts the command called name ("note create"), with the global flags
// registered.
type CLI func(name string) *Command

// Command is one CLI command: its flags, input and output.
type Command struct {
	Flags *flag.FlagSet
	// JSON is --json.
	JSON bool
	// Help is what --help prints.
	Help  string
	Stdin io.Reader
	// Stdout takes JSON and help, Styled the human output.
	Stdout, Styled io.Writer
	// Stderr takes what is not the command's result.
	Stderr io.Writer
	// CLI is the installed CLI's name, for the commands a message names.
	CLI string
	// Parsed runs after the flags are parsed (nil: nothing to do).
	Parsed func() error
	// API is what the command's operations run against, once parsed.
	API func() *API
}

// ExitError ends a command with code after it printed its own output.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit %d", e.Code) }

// UsageError prints usage and exits 2. Missing: the command, verb, flag or
// tool is unknown to this CLI, which a newer server may have (ADR 0028).
type UsageError struct {
	Msg     string
	Missing bool
}

func (e UsageError) Error() string { return e.Msg }

// Usagef reports an invalid command or flag.
func Usagef(format string, a ...any) error { return UsageError{Msg: fmt.Sprintf(format, a...)} }

// Missingf is Usagef for a command, verb, flag or tool this CLI lacks.
func Missingf(format string, a ...any) error {
	return UsageError{Msg: fmt.Sprintf(format, a...), Missing: true}
}

// Verb splits args into the verb (def when there is none) and the rest.
func Verb(args []string, def string) (string, []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return def, args
	}
	return args[0], args[1:]
}

// Parse parses flags interspersed with positional args, which it returns. A
// markdown list line ("- [ ] step") is text: no flag starts with a space.
func (c *Command) Parse(args []string) ([]string, error) {
	var pos []string
	for {
		if err := c.Flags.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(c.Stdout, c.Help)
				return nil, err
			}
			rest := c.Flags.Args()
			if at := len(args) - len(rest) - 1; at >= 0 && strings.HasPrefix(args[at], "- ") {
				pos = append(pos, args[at])
				args = rest
				continue
			}
			if strings.HasPrefix(err.Error(), "flag provided but not defined") {
				return nil, Missingf("%s: %v", c.Flags.Name(), err)
			}
			return nil, Usagef("%s: %v", c.Flags.Name(), err)
		}
		rest := c.Flags.Args()
		if len(rest) == 0 {
			if c.Parsed != nil {
				return pos, c.Parsed()
			}
			return pos, nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

// Given reports whether flag name was passed.
func (c *Command) Given(name string) bool {
	found := false
	c.Flags.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

// IfGiven is v when flag name was passed, else nil.
func IfGiven[T any](c *Command, name string, v T) *T {
	if !c.Given(name) {
		return nil
	}
	return &v
}

// ClearableID is --NAME ID, --no-NAME (null) or neither.
func (c *Command) ClearableID(name string, id int64, none bool) (contract.Optional[int64], error) {
	switch {
	case none && c.Given(name):
		return contract.Optional[int64]{}, Usagef("%s: choose --%s or --no-%s", c.Flags.Name(), name, name)
	case none:
		return contract.Optional[int64]{Set: true, Null: true}, nil
	case c.Given(name):
		return contract.Optional[int64]{Set: true, V: id}, nil
	}
	return contract.Optional[int64]{}, nil
}

// SessionFlags register --PREFIX-connection and --PREFIX-session, which keep
// a session's external id and its connection together. The session is nil when
// neither is given.
func (c *Command) SessionFlags(prefix string) func() (*contract.SessionRef, error) {
	var ref contract.SessionRef
	c.Flags.Int64Var(&ref.ConnectionID, prefix+"-connection", 0, "Stage harness connection ID")
	c.Flags.StringVar(&ref.ExternalSessionID, prefix+"-session", "", "external session ID")
	return func() (*contract.SessionRef, error) {
		if !c.Given(prefix+"-connection") && !c.Given(prefix+"-session") {
			return nil, nil
		}
		if ref.ConnectionID <= 0 || strings.TrimSpace(ref.ExternalSessionID) == "" {
			return nil, Usagef("supply --%s-connection and --%s-session together", prefix, prefix)
		}
		return &ref, nil
	}
}

// ReporterFlags register --as, --harness and --session-url: who the caller
// says it is. The reporter is nil when none is given (the CLI then sends your
// harness's name and session id when it has no Stage connection).
func (c *Command) ReporterFlags() func() *ReporterArg {
	var r ReporterArg
	c.Flags.StringVar(&r.Label, "as", "", "what to call you on the task, e.g. your session title")
	c.Flags.StringVar(&r.Harness, "harness", "", "your harness or app by name")
	c.Flags.StringVar(&r.URL, "session-url", "", "a link to your session")
	return func() *ReporterArg {
		if !c.Given("as") && !c.Given("harness") && !c.Given("session-url") {
			return nil
		}
		return &r
	}
}

// OneID is the id that is the only positional arg.
func (c *Command) OneID(pos []string) (int64, error) {
	if len(pos) != 1 {
		return 0, Usagef("%s: want one id", c.Flags.Name())
	}
	return ParseID(pos[0])
}

// ParseID parses a positive id.
func ParseID(s string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, Usagef("invalid id %q", s)
	}
	return id, nil
}

// ParseIDs parses task ids.
func ParseIDs(ss []string) ([]int64, error) {
	var ids []int64
	for _, p := range ss {
		id, err := ParseID(strings.TrimPrefix(p, "#"))
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// CSV splits comma-separated values.
func CSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Texts collects a repeated text flag in order (a value may hold commas).
type Texts []string

func (t *Texts) String() string { return strings.Join(*t, ", ") }

func (t *Texts) Set(v string) error {
	*t = append(*t, v)
	return nil
}

// BodyFlags register --body and --body-file ("-" reads stdin in both) and
// return their text, nil when neither is given.
func (c *Command) BodyFlags() func() (*string, error) {
	var body, file string
	c.Flags.StringVar(&body, "body", "", "markdown (- = stdin)")
	c.Flags.StringVar(&file, "body-file", "", "read the markdown from a file (- = stdin)")
	return func() (*string, error) {
		switch {
		case c.Given("body") && c.Given("body-file"):
			return nil, Usagef("%s: choose --body or --body-file", c.Flags.Name())
		case c.Given("body") && body != "-":
			return &body, nil
		case c.Given("body") || file == "-":
			return c.ReadStdin()
		case c.Given("body-file"):
			b, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			text := string(b)
			return &text, nil
		}
		return nil, nil
	}
}

// ReadStdin is all of stdin.
func (c *Command) ReadStdin() (*string, error) {
	b, err := io.ReadAll(c.Stdin)
	if err != nil {
		return nil, err
	}
	text := string(b)
	return &text, nil
}

// Out prints v as JSON (--json) or with human.
func (c *Command) Out(v any, human func(io.Writer)) error {
	if c.JSON {
		enc := json.NewEncoder(c.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human(c.Styled)
	return nil
}
