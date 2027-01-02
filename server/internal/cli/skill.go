package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/install"
)

// runGuide is `stage guide [TOPIC|--all]`: the agent workflow guidance of
// this version, which the Stage skill points at.
func runGuide(env Env, args []string) error {
	cli := env.CLIName()
	switch {
	case len(args) == 0:
		fmt.Fprintln(env.Stdout, agenttools.GuideBasics(cli))
		return nil
	case len(args) > 1:
		return Usagef("guide: want one topic")
	case args[0] == "--all":
		fmt.Fprintln(env.Stdout, agenttools.GuideAll(cli))
		return nil
	}
	text, err := agenttools.GuideFor(cli, args[0])
	if err != nil {
		return Usagef("guide: %v", err)
	}
	fmt.Fprintln(env.Stdout, text)
	return nil
}

// Skill manages the Stage skill of this machine's agents.
func (e Env) Skill() *agentskill.Manager {
	return install.Skill(e.InstallDeps(), e.Executable, func(command string) bool {
		return e.LookPath != nil && e.LookPath(command) == nil
	})
}

// runSkill is `stage skill [install|remove]`: the Stage skill in this
// machine's agent folders (docs/install.md#agent-skill).
func runSkill(env Env, args []string) error {
	v, rest := verb(args, "status")
	c := newCmd(env, "skill "+v)
	if err := c.parse(rest); err != nil {
		return err
	}
	if len(c.pos) > 0 {
		return Usagef("skill: unexpected argument %q", c.pos[0])
	}
	m := env.Skill()
	var st *agentskill.State
	switch v {
	case "status":
		if st = m.Sync(); st == nil {
			return fmt.Errorf("this %s was not installed by the Stage installer, so it does not update the skill: `%s skill install` writes it once", env.CLIName(), env.CLIName())
		}
	case agentskill.ActionInstall, agentskill.ActionRemove:
		var err error
		if st, err = m.Do(v); err != nil {
			return err
		}
	default:
		return missingf("skill %s: unknown (want install, remove or no verb)", v)
	}
	if err := c.out(st, func(w io.Writer) { printSkill(w, st, env.CLIName()) }); err != nil {
		return err
	}
	if st.Status == agentskill.StatusFailed {
		return ExitError{Code: 1}
	}
	return nil
}

var agentLabels = func() map[string]string {
	out := map[string]string{}
	for _, a := range agentTargets {
		out[a.name] = a.label
	}
	return out
}()

// placeAgents names who reads p.
func placeAgents(p agentskill.Place) string {
	if len(p.Agents) == 0 {
		return "Other agents"
	}
	names := make([]string, len(p.Agents))
	for i, a := range p.Agents {
		names[i] = agentLabels[a]
	}
	return strings.Join(names, ", ")
}

func printSkill(w io.Writer, st *agentskill.State, cli string) {
	switch st.Status {
	case agentskill.StatusCurrent:
		Success(w, "The Stage skill is up to date")
	case agentskill.StatusEdited:
		Warn(w, "You edited the Stage skill, so Stage leaves it alone")
	case agentskill.StatusFailed:
		Line(w, ToneBad, "Couldn't install the Stage skill")
	case agentskill.StatusRemoved:
		Success(w, "The Stage skill is removed and stays away")
	default:
		labels := make([]string, len(agentTargets))
		for i, a := range agentTargets {
			labels[i] = a.label
		}
		Warn(w, "No agents found (%s)", strings.Join(labels, ", "))
	}
	width := 0
	for _, p := range st.Places {
		width = max(width, len(placeAgents(p)))
	}
	for _, p := range st.Places {
		note := ""
		if p.Status != st.Status || p.Status == agentskill.StatusEdited {
			note = " " + Dim("("+p.Status+")")
		}
		kvPad(w, width, placeAgents(p), "%s%s", p.Dir, note)
		if p.Problem != nil {
			fmt.Fprintf(w, "  %s\n", p.Problem.Message)
			if p.Problem.Command != "" {
				fmt.Fprintf(w, "    %s\n", CmdText(p.Problem.Command))
			}
		}
	}
	switch st.Status {
	case agentskill.StatusEdited:
		NextSteps(w, Step{cli + " skill install", "replace it with Stage's; yours is kept beside it"})
	case agentskill.StatusFailed:
		NextSteps(w, Step{cli + " skill install", "try again"})
	case agentskill.StatusRemoved:
		NextSteps(w, Step{cli + " skill install", "bring it back"})
	}
}

// printInstalledSkill is the skill's line after an install or update.
func printInstalledSkill(w io.Writer, st *agentskill.State, cli string) {
	if st == nil {
		return
	}
	switch st.Status {
	case agentskill.StatusCurrent:
		var who []string
		for _, p := range st.Places {
			if p.Status == agentskill.StatusCurrent {
				who = append(who, placeAgents(p))
			}
		}
		KV(w, "skill", "up to date for %s", strings.Join(who, ", "))
	case agentskill.StatusEdited:
		KV(w, "skill", "not updated: you edited it (%s skill)", cli)
	case agentskill.StatusFailed:
		KV(w, "skill", "%s (%s skill)", ToneWarn.Paint("not installed"), cli)
	case agentskill.StatusNone:
		KV(w, "skill", "%s", Dim("no agents found; "+cli+" skill install adds it later"))
	}
}
