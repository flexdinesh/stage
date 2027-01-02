package elevated

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/elevate"
)

// Status is a command as its agent sees it.
type Status struct {
	ID string `json:"id"`
	// State is pending (waits for the user's approval), running, asking
	// (waits for the user's reply), succeeded, failed, denied, expired,
	// stopped or lost.
	State string `json:"state"`
	// Where it runs.
	MachineID    int64     `json:"machineId"`
	MachineLabel string    `json:"machineLabel"`
	Command      string    `json:"command"`
	ExitCode     *int      `json:"exitCode,omitempty"`
	Output       string    `json:"output"`
	Expires      time.Time `json:"expires"`
	Message      string    `json:"message"`
}

// Ended: the state no longer changes.
func Ended(state string) bool {
	switch state {
	case db.ElevatedPending, db.ElevatedRunning, "asking":
		return false
	}
	return true
}

// View is a command as the person who answers it sees it.
type View struct {
	ID     string `json:"id"`
	TaskID *int64 `json:"taskId"`
	// Private: a run the machine's owner does not see, so its task, reason,
	// question and output are left out.
	Private bool `json:"private,omitempty"`
	// By is whose command it is, in a machine's list on a shared server.
	By           *db.ElevatedPerson `json:"by,omitempty"`
	MachineID    int64              `json:"machineId"`
	MachineLabel string             `json:"machineLabel"`
	Command      string             `json:"command"`
	Root         bool               `json:"root"`
	User         string             `json:"user"`
	Dir          string             `json:"dir"`
	Reason       string             `json:"reason"`
	// State is the agent's Status.State, and screen.
	State string `json:"state"`
	// Rejected: the last password was wrong and nothing ran.
	Rejected bool `json:"rejected"`
	// Offline: the machine is not connected, so the state is its last known.
	Offline bool `json:"offline"`
	// Overtime: Stage stopped it at the time limit.
	Overtime  bool            `json:"overtime"`
	Prompt    *elevate.Prompt `json:"prompt"`
	Output    string          `json:"output"`
	ExitCode  *int            `json:"exitCode"`
	CreatedAt time.Time       `json:"createdAt"`
	ExpiresAt time.Time       `json:"expiresAt"`
	StartedAt *time.Time      `json:"startedAt"`
	EndedAt   *time.Time      `json:"endedAt"`
}

func (s *Service) viewOf(e db.Elevated) View {
	v := View{ID: e.ID, TaskID: e.TaskID, MachineID: e.MachineID, MachineLabel: e.MachineLabel, Command: Display(e), Root: e.Root, User: e.User, Dir: visible(e.Dir), Reason: e.Reason,
		State: e.State, Overtime: e.Overtime, ExitCode: e.ExitCode, CreatedAt: e.Created, ExpiresAt: e.Expires, StartedAt: e.Started, EndedAt: e.Ended}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.live[e.ID]
	if l == nil {
		return v
	}
	v.Rejected = e.State == db.ElevatedPending && l.rejected
	v.Output = string(l.out)
	if e.State == db.ElevatedRunning {
		v.Offline, v.Prompt = l.offline, l.status.Prompt
		v.Output += l.status.Line
		if l.status.State == elevate.Asking || l.status.State == elevate.Screen {
			v.State = string(l.status.State)
		}
	}
	return v
}

func (s *Service) view(ctx context.Context, id string) (View, error) {
	e, err := s.Store.ElevatedCommand(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.viewOf(e), nil
}

// listed is l as its machine's list shows it.
func (s *Service) listed(l db.ListedElevated) View {
	v := s.viewOf(l.Elevated)
	v.By = l.By
	if l.Private {
		v.Private, v.TaskID, v.Reason, v.Prompt, v.Output = true, nil, "", nil, ""
	}
	return v
}

func (s *Service) views(es []db.Elevated) []View {
	out := []View{}
	for _, e := range es {
		out = append(out, s.viewOf(e))
	}
	return out
}

// ForTask are the current run's commands, newest first, for a person who
// may answer them.
func (s *Service) ForTask(ctx context.Context, task int64) ([]View, error) {
	run, err := s.Store.ElevatedRun(ctx, task, db.LiveInteract)
	if err != nil {
		return nil, err
	}
	es, err := s.Store.ElevatedForRun(ctx, run)
	if len(es) > recent {
		es = es[:recent]
	}
	return s.views(es), err
}

// ForMachine are machine's latest commands, newest first: every one for its
// owner, else the person's own.
func (s *Service) ForMachine(ctx context.Context, machine int64) ([]View, error) {
	es, err := s.Store.ElevatedForMachine(ctx, machine, recent)
	out := []View{}
	for _, e := range es {
		out = append(out, s.listed(e))
	}
	return out, err
}

// Await is command id of the caller's run, after up to wait for a change.
func (s *Service) Await(ctx context.Context, caller db.CallerSession, id string, wait time.Duration) (Status, error) {
	run, err := s.agentRun(ctx, caller)
	if err != nil {
		return Status{}, err
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	first := ""
	for {
		changed := s.changed(id) // before the read, so no change is missed
		e, err := s.Store.ElevatedCommand(ctx, id)
		if err == nil && (e.TaskID == nil || *e.TaskID != run.TaskID || e.Attempt != run.Attempt) {
			err = db.ErrNotFound
		}
		if err != nil {
			return Status{}, err
		}
		access, err := s.Store.ElevatedAccess(ctx, e.MachineID)
		if err != nil {
			return Status{}, err
		}
		st := s.status(e)
		if !access.Use {
			st = withheld(st)
		}
		if first == "" {
			first = st.State
		}
		if Ended(st.State) {
			if !e.Told {
				s.markTold(e)
			}
			return st, nil
		}
		if st.State != first || wait <= 0 {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-timer.C:
			return st, nil
		case <-changed:
		}
	}
}

func (s *Service) status(e db.Elevated) Status {
	v := s.viewOf(e)
	st := Status{ID: v.ID, State: v.State, MachineID: v.MachineID, MachineLabel: v.MachineLabel, Command: v.Command, ExitCode: v.ExitCode, Output: v.Output, Expires: v.ExpiresAt}
	if st.State == string(elevate.Screen) {
		st.State = "asking"
	}
	st.Message = outcome(e, st.State)
	return st
}

// withheld is st for a run whose account lost the machine: that it ended or
// will, and nothing it did there.
func withheld(st Status) Status {
	st.ExitCode, st.Output = nil, ""
	st.Message = "This run's account can no longer use the machine. Stage ends its commands there and shows no results. Changes already made stay."
	return st
}

func outcome(e db.Elevated, state string) string {
	switch state {
	case db.ElevatedPending:
		return "Waiting for the user to approve this command in Stage."
	case db.ElevatedRunning:
		return "The command is running."
	case "asking":
		return "The command asks the user something in Stage. Only the user can answer."
	case db.ElevatedSucceeded:
		return "The command succeeded."
	case db.ElevatedFailed:
		return fmt.Sprintf("The command failed with exit code %d.", *e.ExitCode)
	case db.ElevatedDenied:
		return "The user denied this command. Nothing ran. Do not ask for it again unless they say so."
	case db.ElevatedExpired:
		return "Nobody approved this command in time. Nothing ran."
	case db.ElevatedStopped:
		if e.Overtime {
			return "Stage stopped the command at its 30 minute limit. Changes it already made stay."
		}
		return "The command was stopped. Changes it already made stay."
	}
	return "Stage lost contact with the machine while the command ran. Check what it did before running it again."
}

// message is what a session is told once its command ended. access: its
// account may still use the machine.
func (s *Service) message(e db.Elevated, access bool) string {
	st := s.status(e)
	if !access {
		st = withheld(st)
	}
	text := fmt.Sprintf("Stage: the command you asked for on %s has ended.\n\n%s\n\n%s", strings.TrimSpace(fmt.Sprintf("%s (machine %d)", visible(st.MachineLabel), st.MachineID)), indent(st.Command), st.Message)
	out := strings.TrimSpace(st.Output)
	if out == "" {
		return text
	}
	if over := len(out) - toldOutput; over > 0 {
		for !utf8.RuneStart(out[over]) {
			over++
		}
		out = "[earlier output cut]\n" + out[over:]
	}
	return text + "\n\nWhat it printed:\n\n" + indent(out)
}

func indent(s string) string { return "    " + strings.ReplaceAll(s, "\n", "\n    ") }

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// Display is e as a person reviews it: what they typed, or its arguments
// quoted so each boundary and hidden character shows.
func Display(e db.Elevated) string {
	line := ""
	if e.TaskID == nil && len(e.Argv) == 3 {
		line = visible(e.Argv[2])
	} else {
		args := make([]string, len(e.Argv))
		for i, a := range e.Argv {
			if args[i] = a; !plainArg.MatchString(a) {
				args[i] = "'" + strings.ReplaceAll(visible(a), "'", `'\''`) + "'"
			}
		}
		line = strings.Join(args, " ")
	}
	if e.Root {
		return "sudo " + line
	}
	return line
}

// visible escapes what would not show, or would reorder the line.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || unicode.IsPrint(r) && !unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) && r != '\u2800' {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, `\u{%x}`, r)
		}
	}
	return b.String()
}
