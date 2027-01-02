package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	contextcap "github.com/flexdinesh/stage/server/internal/capabilities/context"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
)

// agentTarget is a coding agent `stage setup` configures. Paths are
// relative to the home directory.
type agentTarget struct {
	name, label string
	// command and home detect the agent: on PATH, or its config dir exists.
	command, home string
	// mcp: `stage setup --mcp` can register the stdio server with it, and
	// mcpConfig is where that registration lives.
	mcp       bool
	mcpConfig string
}

var agentTargets = []agentTarget{
	{name: "claude", label: "Claude Code", command: "claude", home: ".claude", mcp: true, mcpConfig: ".claude.json"},
	{name: "codex", label: "Codex", command: "codex", home: ".codex", mcp: true, mcpConfig: ".codex/config.toml"},
	{name: "opencode", label: "OpenCode", command: "opencode", home: ".config/opencode"},
}

func (a agentTarget) detected(env Env) bool {
	if env.LookPath != nil && env.LookPath(a.command) == nil {
		return true
	}
	st, err := os.Stat(filepath.Join(env.Home, a.home))
	return err == nil && st.IsDir()
}

// agentFlags registers --claude, --codex and --opencode; the returned
// function is the chosen agents (none chosen: detectedOnly ones).
func agentFlags(c *cmd, env Env) func(detectedOnly bool) []agentTarget {
	chosen := make([]bool, len(agentTargets))
	for i, a := range agentTargets {
		c.fs.BoolVar(&chosen[i], a.name, false, a.label)
	}
	return func(detectedOnly bool) []agentTarget {
		var out []agentTarget
		for i, a := range agentTargets {
			if chosen[i] {
				out = append(out, a)
			}
		}
		if len(out) > 0 || !detectedOnly {
			return out
		}
		for _, a := range agentTargets {
			if a.detected(env) {
				out = append(out, a)
			}
		}
		return out
	}
}

// setupAgents is `stage setup [--claude] [--codex] [--opencode] [--mcp]
// [--check]`: installs or updates the Stage skill, prints the optional parts
// (the instructions snippet and MCP), registers the stdio MCP server with the
// chosen (default: detected) agents with --mcp, then checks. --check only
// reports (exit 1 on problems).
func setupAgents(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "setup")
	agents := agentFlags(c, env)
	var mcp, check bool
	var credentialFile string
	c.fs.BoolVar(&mcp, "mcp", false, "also register the stdio MCP server (Claude Code, Codex)")
	c.fs.BoolVar(&check, "check", false, "report only: write nothing")
	c.fs.StringVar(&credentialFile, "credential-file", "", "private agent credential file for network stdio MCP")
	var profile string
	c.fs.StringVar(&profile, "profile", "", "MCP tool profile with --mcp: full (default) or runner")
	if err := c.parse(args); err != nil {
		return err
	}
	if len(c.pos) > 0 {
		return Usagef("setup: unexpected argument %q", c.pos[0])
	}
	p, err := agenttools.ParseProfile(profile)
	if err != nil {
		return Usagef("setup: %v", err)
	}
	if p != agenttools.ProfileFull && !mcp {
		return Usagef("setup: --profile applies to --mcp")
	}
	chosen := agents(true)
	if !check {
		skill := env.Skill().Sync()
		if !c.JSON {
			printAgentSetup(env.Output(), env.CLIName(), skill)
		}
		if mcp && len(chosen) == 0 {
			Warn(env.Output(), "No agents found (Claude Code, Codex, OpenCode); pass --claude, --codex or --opencode")
		}
		if mcp {
			var mcpArgs []string
			for _, a := range chosen {
				if a.mcp {
					mcpArgs = append(mcpArgs, "--"+a.name)
				} else {
					target, file, err := mcpAgentTarget(ctx, env, c.url, credentialFile, false)
					if err != nil {
						return err
					}
					command := shellArg(env.Executable) + " mcp"
					if p != agenttools.ProfileFull {
						command += " --profile " + string(p)
					}
					if target == "" {
						target = c.url
					}
					if target != "" {
						command += " --url " + shellArg(target)
					}
					Warn(env.Output(), "Register %s as a local MCP server named %s in %s", CmdText(command), mcpName, a.label)
					if file != "" {
						fmt.Fprintf(env.Stdout, "Set %s in the MCP server's environment to %s.\n", agentCredentialEnv, file)
					}
				}
			}
			if len(mcpArgs) > 0 {
				if c.url != "" {
					mcpArgs = append(mcpArgs, "--url", c.url)
				}
				if credentialFile != "" {
					mcpArgs = append(mcpArgs, "--credential-file", credentialFile)
				}
				if p != agenttools.ProfileFull {
					mcpArgs = append(mcpArgs, "--profile", string(p))
				}
				if err := setupMCP(ctx, env, mcpArgs); err != nil {
					return err
				}
			}
		}
		fmt.Fprintln(env.Stdout)
	}
	report := setupCheck(ctx, env, c.url, credentialFile, chosen)
	human := func(w io.Writer) { printSetupReport(w, report, env.Home, env.CLIName(), check) }
	if err := c.out(report, human); err != nil {
		return err
	}
	if check && report.Problems > 0 {
		return ExitError{Code: 1}
	}
	return nil
}

// setupReport is what `stage setup` checks.
type setupReport struct {
	CLI      checkLine    `json:"cli"`
	Server   checkLine    `json:"server"`
	Caller   checkLine    `json:"caller"`
	Agents   []agentCheck `json:"agents"`
	Problems int          `json:"problems"`
	// mcpOptional names the agents setup --mcp could register with.
	mcpOptional []string
}

// checkLine is one checked item: info (nothing to do), ok, note (fine, but
// worth knowing) or problem.
type checkLine struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}

type agentCheck struct {
	Agent string    `json:"agent"`
	MCP   checkLine `json:"mcp"`
}

func info(format string, a ...any) checkLine { return checkLine{"info", fmt.Sprintf(format, a...)} }
func ok(format string, a ...any) checkLine   { return checkLine{"ok", fmt.Sprintf(format, a...)} }
func note(format string, a ...any) checkLine { return checkLine{"note", fmt.Sprintf(format, a...)} }
func problem(format string, a ...any) checkLine {
	return checkLine{"problem", fmt.Sprintf(format, a...)}
}

func setupCheck(ctx context.Context, env Env, url, credentialFile string, agents []agentTarget) setupReport {
	var r setupReport
	cli := env.CLIName()
	switch path, err := which(env, cli); {
	case err != nil:
		r.CLI = problem("%s is not on PATH; agents run `%s`: add %s to PATH", cli, cli, filepath.Dir(env.Executable))
	case path != "" && !sameFile(path, env.Executable):
		r.CLI = note("%s on PATH is %s, not this binary (%s)", cli, path, env.Executable)
	default:
		r.CLI = ok("%s", env.Executable)
	}

	res := client.ResolveAgent(url, env.Getenv)
	h, err := client.New(res.URL).Health(ctx)
	switch {
	case err != nil:
		r.Server = problem("stage not reachable at %s (%s): %v", res.URL, res.Source, err)
	case h.APIVersion != 0 && h.APIVersion != buildinfo.APIVersion:
		r.Server = problem("stage at %s: server API %d, this CLI %d: update one of them", res.URL, h.APIVersion, buildinfo.APIVersion)
	default:
		r.Server = ok("stage %s at %s (%s)", h.Version, res.URL, res.Source)
	}

	if err == nil {
		cx, cerr := setupCaller(ctx, env, url, credentialFile, h.SharedAccess)
		switch {
		case cerr != nil:
			r.Caller = problem("%v", cerr)
		case cx.Session != nil:
			r.Caller = ok("session %s on connection %d (from %s)", cx.Session.ExternalSessionID, cx.Session.ConnectionID, cx.SessionSource)
		case cx.CallerWarning != "":
			r.Caller = problem("%s", cx.CallerWarning)
		default:
			r.Caller = info("none here (agents get it from their harness)")
		}
	} else {
		r.Caller = info("not checked: no server")
	}

	for _, a := range agents {
		ac := agentCheck{Agent: a.label, MCP: mcpCheck(env, a)}
		r.Agents = append(r.Agents, ac)
		if a.mcp && ac.MCP.Status != "ok" {
			r.mcpOptional = append(r.mcpOptional, a.label)
		}
	}
	for _, l := range r.lines() {
		if l.Status == "problem" {
			r.Problems++
		}
	}
	return r
}

func setupCaller(ctx context.Context, env Env, url, file string, shared bool) (contextcap.ShowOut, error) {
	if shared || file != "" {
		target, credentialFile, err := mcpAgentTarget(ctx, env, url, file, false)
		if err != nil {
			return contextcap.ShowOut{}, err
		}
		if target != "" {
			url = target
		}
		if credentialFile != "" {
			getenv := env.Getenv
			env.Getenv = func(key string) string {
				if key == agentCredentialEnv {
					return credentialFile
				}
				return getenv(key)
			}
		}
	}
	return contextcap.Show(ctx, &(&cmd{env: env, url: url}).ops().API, capability.CallerArgs{})
}

func shellArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func (r setupReport) lines() []checkLine {
	out := []checkLine{r.CLI, r.Server, r.Caller}
	for _, a := range r.Agents {
		out = append(out, a.MCP)
	}
	return out
}

// mcpCheck reads the agent's MCP config for a server named mcpName.
func mcpCheck(env Env, a agentTarget) checkLine {
	if !a.mcp {
		return info("not set by %s setup (optional)", env.CLIName())
	}
	path := filepath.Join(env.Home, a.mcpConfig)
	b, err := os.ReadFile(path)
	registered := false
	if err == nil {
		if a.name == "claude" {
			var cfg struct {
				MCPServers map[string]json.RawMessage `json:"mcpServers"`
			}
			if json.Unmarshal(b, &cfg) == nil {
				_, registered = cfg.MCPServers[mcpName]
			}
		} else {
			registered = strings.Contains(string(b), "[mcp_servers."+mcpName+"]")
		}
	}
	if registered {
		return ok("registered as %s", mcpName)
	}
	return info("not registered (optional)")
}

func which(env Env, name string) (string, error) {
	if env.Which != nil {
		return env.Which(name)
	}
	if env.LookPath == nil {
		return "", errors.New("unknown")
	}
	return "", env.LookPath(name)
}

func sameFile(a, b string) bool {
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(sa, sb)
}

// checkRank orders statuses by severity: info < ok < note < problem.
func checkRank(status string) int {
	switch status {
	case "ok":
		return 1
	case "note":
		return 2
	case "problem":
		return 3
	}
	return 0
}

// groupTone is a group heading's tone: its worst line (info counts as ok).
func groupTone(lines ...checkLine) Tone {
	worst := 0
	for _, l := range lines {
		worst = max(worst, checkRank(l.Status))
	}
	switch worst {
	case 2:
		return ToneWarn
	case 3:
		return ToneBad
	}
	return ToneOK
}

// printSetupReport prints the server group, then one group per agent: a
// heading with the group's worst glyph and a dim-labeled row per item.
// Paths under home print as ~/; check adds the skill command to the next
// steps: it writes, so the check leaves it alone.
func printSetupReport(w io.Writer, r setupReport, home, cli string, check bool) {
	tilde := func(s string) string {
		if home == "" || home == "/" {
			return s
		}
		return strings.ReplaceAll(s, strings.TrimSuffix(home, "/")+"/", "~/")
	}
	row := func(label string, l checkLine) {
		d := tilde(l.Detail)
		switch l.Status {
		case "info":
			d = Dim(d)
		case "note":
			d = ToneWarn.Paint(d)
		case "problem":
			d = ToneBad.Paint(d)
		}
		KV(w, label, "%s", d)
	}
	Line(w, groupTone(r.Server, r.CLI, r.Caller), "%s", tilde(r.Server.Detail))
	row("cli", r.CLI)
	row("caller", r.Caller)
	for _, a := range r.Agents {
		fmt.Fprintln(w)
		Line(w, groupTone(a.MCP), "%s", a.Agent)
		row("mcp", a.MCP)
	}
	var steps []Step
	if len(r.Agents) == 0 {
		fmt.Fprintln(w)
		Warn(w, "No agents found (Claude Code, Codex, OpenCode)")
		steps = append(steps, Step{cli + " setup --claude|--codex|--opencode", "pick agents to check MCP for"})
	}
	if r.Problems > 0 {
		fmt.Fprintln(w)
		Line(w, ToneBad, "%d problem(s)", r.Problems)
	}
	if check {
		steps = append(steps, Step{cli + " skill", "check the Stage skill of these agents"})
	}
	if len(r.mcpOptional) > 0 {
		steps = append(steps, Step{cli + " setup --mcp", "optional: stdio MCP for " + strings.Join(r.mcpOptional, ", ")})
	}
	if len(steps) > 0 {
		NextSteps(w, steps...)
	}
}

// printAgentSetup prints what an agent on this machine has and can have: the
// Stage skill, which Stage installs itself, then the optional parts, left to
// the user: stdio MCP and the instructions snippet (agenttools.NewAgentSetup's,
// the same Settings shows).
func printAgentSetup(w io.Writer, cli string, skill *agentskill.State) {
	s := agenttools.NewAgentSetup(cli)
	fmt.Fprintln(w)
	if skill == nil {
		Warn(w, "This build does not install the Stage skill by itself")
		NextSteps(w, Step{cli + " skill install", "write it once"})
	} else {
		printSkill(w, skill, cli)
	}
	fmt.Fprintf(w, "\n%s\n", CmdText("Optional"))
	fmt.Fprintf(w, "  Stdio MCP, for agents without a shell: %s %s\n", CmdText(s.MCPCommand), Dim("(Claude Code, Codex)"))
	fmt.Fprintf(w, "  %s\n", Dim("OpenCode: "+s.OpenCodeMCPCommand))
	fmt.Fprintf(w, "  A note for %s:\n\n", strings.Join(s.InstructionFiles, " or "))
	for l := range strings.SplitSeq(strings.TrimRight(s.Snippet, "\n"), "\n") {
		fmt.Fprintln(w, strings.TrimRight("    "+l, " "))
	}
}
