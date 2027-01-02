package ask

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/capability"
)

const help = `stage ask: a question to the user about your task

Usage:
  stage ask user --question TEXT|- [--task ID] [--option TEXT]... [reporter] [--request-id KEY]
                                      ask on a task you claimed; prints the question id. It needs
                                      input until the user answers, and your claim stays open
  stage ask wait QUESTION_ID [--task ID] [--wait 10m]
                                      wait for the answer and print it (exit 3 timeout, 1 withdrawn
                                      by a report or release)

One question at a time. Stage records questions and answers: never ask for
secrets. A session Stage launched for the task asks through its harness instead.

Without --task: the task your session works. --option repeats, up to 10; the
user may also type an answer. - as TEXT reads stdin. The same question reuses
its request id, so a repeat asks nothing new; --request-id KEY asks it again.
reporter: [--as LABEL] [--harness NAME] [--session-url URL], who you are. Both
take --caller-connection ID --caller-session ID. stage task ask ID asks and
with --wait waits. Global flags (--url, --json, --human, --team): stage help.
`

func run(ctx context.Context, cli capability.CLI, args []string) error {
	v, rest := capability.Verb(args, "")
	c := cli(strings.TrimSpace("ask " + v))
	switch v {
	case "user":
		task := taskFlag(c)
		ask := userFlags(c)
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		if len(pos) > 0 {
			return capability.Usagef("ask user: unexpected arguments: the question is --question TEXT")
		}
		_, err = ask(ctx, task(), true)
		return err
	case "wait":
		task := taskFlag(c)
		caller := c.SessionFlags("caller")
		var timeout time.Duration
		c.Flags.DurationVar(&timeout, "wait", 10*time.Minute, "give up after this long (max 1h)")
		pos, err := c.Parse(rest)
		if err != nil {
			return err
		}
		id, err := c.OneID(pos)
		if err != nil {
			return err
		}
		a := WaitArgs{QuestionID: id, TaskID: task()}
		if a.CallerSession, err = caller(); err != nil {
			return err
		}
		return wait(ctx, c, a, timeout)
	case "":
		if _, err := c.Parse(rest); err != nil {
			return err
		}
		return capability.Usagef("ask: want user or wait")
	}
	return capability.Missingf("ask %s: unknown", v)
}

// RunTask is `stage task ask ID --question TEXT [--wait [--timeout D]]`: ask
// user, then wait.
func RunTask(ctx context.Context, cli capability.CLI, args []string) error {
	c := cli("task ask")
	ask := userFlags(c)
	var waits bool
	var timeout time.Duration
	c.Flags.BoolVar(&waits, "wait", false, "wait for the answer and print it")
	c.Flags.DurationVar(&timeout, "timeout", time.Hour, "with --wait: give up after this long (max 1h)")
	pos, err := c.Parse(args)
	if err != nil {
		return err
	}
	id, err := c.OneID(pos)
	if err != nil {
		return err
	}
	question, err := ask(ctx, &id, !waits)
	if err != nil || !waits {
		return err
	}
	return wait(ctx, c, WaitArgs{QuestionID: question, TaskID: &id}, timeout)
}

func taskFlag(c *capability.Command) func() *int64 {
	var id int64
	c.Flags.Int64Var(&id, "task", 0, "the task (default: the one your session works)")
	return func() *int64 { return capability.IfGiven(c, "task", id) }
}

// userFlags register a question's flags and return what asks it once they are
// parsed, printing it if asked to, and gives its id.
func userFlags(c *capability.Command) func(ctx context.Context, task *int64, print bool) (int64, error) {
	var a UserArgs
	var options capability.Texts
	caller, reporter := c.SessionFlags("caller"), c.ReporterFlags()
	c.Flags.StringVar(&a.Question, "question", "", "what to ask the user (- = stdin)")
	c.Flags.Var(&options, "option", "a suggested answer (repeatable, up to 10); the user may also type one")
	c.Flags.StringVar(&a.RequestID, "request-id", "", "idempotency key (default: derived from the question)")
	return func(ctx context.Context, task *int64, print bool) (int64, error) {
		if a.Question == "-" {
			text, err := c.ReadStdin()
			if err != nil {
				return 0, err
			}
			a.Question = *text
		}
		if strings.TrimSpace(a.Question) == "" {
			return 0, capability.Usagef("%s: --question is required", c.Flags.Name())
		}
		a.Options, a.Reporter = options, reporter()
		if a.RequestID == "" {
			raw, _ := json.Marshal(a)
			sum := sha256.Sum256(raw)
			a.RequestID = fmt.Sprintf("ask-%x", sum[:8])
		}
		a.TaskID = task
		var err error
		if a.CallerSession, err = caller(); err != nil {
			return 0, err
		}
		res, err := User(ctx, c.API(), a)
		if err != nil {
			return 0, err
		}
		if res.Question == nil {
			return 0, fmt.Errorf("%s: the server returned no question", c.Flags.Name())
		}
		q := *res.Question
		if !print {
			return q.ID, nil
		}
		return q.ID, c.Out(res, func(w io.Writer) {
			if res.Replayed {
				capability.Warn(w, "Question %d was already asked on task %d", q.ID, res.Task.ID)
			} else {
				capability.Success(w, "Asked question %d on task %d; it needs input until the user answers", q.ID, res.Task.ID)
			}
			capability.PrintQuestion(w, q)
		})
	}
}

// wait waits for a's answer and prints it.
func wait(ctx context.Context, c *capability.Command, a WaitArgs, timeout time.Duration) error {
	a.TimeoutSeconds = int(timeout.Seconds())
	out, err := Wait(ctx, c.API(), a)
	if err != nil {
		return err
	}
	answered := out.Question != nil && out.Question.Answer != nil
	if err := c.Out(out, func(w io.Writer) {
		switch {
		case answered:
			fmt.Fprintln(w, *out.Question.Answer)
		case out.TimedOut:
			capability.Warn(w, "Timed out waiting for the answer to question %d", a.QuestionID)
		default:
			capability.Warn(w, "Question %d was withdrawn; task %d is %s", a.QuestionID, out.Task.ID, out.Task.State)
		}
	}); err != nil {
		return err
	}
	switch {
	case answered:
		return nil
	case out.TimedOut:
		return capability.ErrTimeout
	default:
		return fmt.Errorf("question %d was not answered", a.QuestionID)
	}
}
