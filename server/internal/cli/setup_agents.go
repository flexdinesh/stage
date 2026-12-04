package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/client"
)

// agentTarget is a coding agent `stage setup` configures. Paths are
// relative to the home directory.
type agentTarget struct {
	name, label string
	// command and home detect the agent: on PATH, or its config dir exists.
	command, home string
	// skills is the user skills directory the agent loads SKILL.md from.
	// Codex and OpenCode both load ~/.agents/skills (OpenCode also loads
	// ~/.claude/skills).
	skills string
	// instructions is its global instruction file ("" none).
	instructions string
	// mcp: `stage setup --mcp` can register the stdio server with it, and
	// mcpConfig is where that registration lives.
	mcp       bool
	mcpConfig string
}

var agentTargets = []agentTarget{
	{name: "claude", label: "Claude Code", command: "claude", home: ".claude", skills: ".claude/skills", instructions: ".claude/CLAUDE.md", mcp: true, mcpConfig: ".claude.json"},
	{name: "codex", label: "Codex", command: "codex", home: ".codex", skills: ".agents/skills", instructions: ".codex/AGENTS.md", mcp: true, mcpConfig: ".codex/config.toml"},
	{name: "opencode", label: "OpenCode", command: "opencode", home: ".config/opencode", skills: ".agents/skills"},
}

func (a agentTarget) skillPath(env Env) string {
	return filepath.Join(env.Home, a.skills, env.cliName(), "SKILL.md")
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

// writeFile writes content to path (creating its directory) unless it is
// already current; reports what it did.
func writeFile(env Env, path, content string) error {
	cur, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if string(cur) == content {
		unchanged(env.stdout(), path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	success(env.stdout(), "Wrote %s", path)
	return nil
}

// installSkills writes the Stage skill for agents (once per shared
// directory).
func installSkills(env Env, agents []agentTarget) error {
	content := agenttools.Skill(env.cliName())
	var done []string
	for _, a := range agents {
		path := a.skillPath(env)
		if slices.Contains(done, path) {
			continue
		}
		done = append(done, path)
		if err := writeFile(env, path, content); err != nil {
			return err
		}
	}
	return nil
}

// refreshSkills rewrites each existing, outdated Stage skill this CLI
// wrote (frontmatter name is its name), once per shared directory: an
// install or update refreshes the skill text; it never adds one.
func refreshSkills(env Env) (notes, warnings []string) {
	if env.Home == "" {
		return nil, nil
	}
	cli := env.cliName()
	content := agenttools.Skill(cli)
	var done []string
	for _, a := range agentTargets {
		path := a.skillPath(env)
		if slices.Contains(done, path) {
			continue
		}
		done = append(done, path)
		cur, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("skill %s not refreshed: %v", path, err))
			continue
		}
		if skillName(string(cur)) != cli || string(cur) == content {
			continue
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			warnings = append(warnings, fmt.Sprintf("skill %s not refreshed: %v", path, err))
			continue
		}
		notes = append(notes, "Refreshed "+path)
	}
	return notes, warnings
}

// skillName is a SKILL.md's frontmatter name ("" none).
func skillName(content string) string {
	rest, ok := strings.CutPrefix(content, "---\n")
	if !ok {
		return ""
	}
	for l := range strings.SplitSeq(rest, "\n") {
		if strings.TrimSpace(l) == "---" {
			break
		}
		if v, ok := strings.CutPrefix(l, "name:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// setupSkill is `stage setup skill [--claude] [--codex] [--opencode]`:
// the Stage skill only (default: every detected agent).
func setupSkill(env Env, args []string) error {
	c := newCmd(env, "setup skill")
	agents := agentFlags(c, env)
	if err := c.parse(args); err != nil {
		return err
	}
	chosen := agents(true)
	if len(chosen) == 0 {
		warn(env.stdout(), "No agents found (Claude Code, Codex, OpenCode); pass --claude, --codex or --opencode")
		return nil
	}
	return installSkills(env, chosen)
}

// setupAgents is `stage setup [--claude] [--codex] [--opencode] [--mcp]
// [--check]`: for each chosen (default: detected) agent, the Stage skill and
// the instruction pointer, the stdio MCP server with --mcp; then the check.
// --check only reports (exit 1 on problems).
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
		return usagef("setup: unexpected argument %q", c.pos[0])
	}
	p, err := agenttools.ParseProfile(profile)
	if err != nil {
		return usagef("setup: %v", err)
	}
	if p != agenttools.ProfileFull && !mcp {
		return usagef("setup: --profile applies to --mcp")
	}
	chosen := agents(true)
	if !check {
		if len(chosen) == 0 {
			warn(env.stdout(), "No agents found (Claude Code, Codex, OpenCode); pass --claude, --codex or --opencode")
		}
		if err := installSkills(env, chosen); err != nil {
			return err
		}
		for _, a := range chosen {
			if a.instructions == "" {
				continue
			}
			path := filepath.Join(env.Home, a.instructions)
			if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
				continue
			}
			if err := upsertInstructions(env, path); err != nil {
				return err
			}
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
					warn(env.stdout(), "Register %s as a local MCP server named %s in %s", cmdText(command), mcpName, a.label)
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
	human := func(w io.Writer) { printSetupReport(w, report, env.Home, env.cliName(), check) }
	if err := c.out(report, human); err != nil {
		return err
	}
	if check && report.Problems > 0 {
		return exitError{1}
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
	// setupFixes: running setup fixes a problem (a skill or Stage block).
	setupFixes bool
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
	Agent        string    `json:"agent"`
	Skill        checkLine `json:"skill"`
	Instructions checkLine `json:"instructions"`
	MCP          checkLine `json:"mcp"`
}

func info(format string, a ...any) checkLine { return checkLine{"info", fmt.Sprintf(format, a...)} }
func ok(format string, a ...any) checkLine   { return checkLine{"ok", fmt.Sprintf(format, a...)} }
func note(format string, a ...any) checkLine { return checkLine{"note", fmt.Sprintf(format, a...)} }
func problem(format string, a ...any) checkLine {
	return checkLine{"problem", fmt.Sprintf(format, a...)}
}

func setupCheck(ctx context.Context, env Env, url, credentialFile string, agents []agentTarget) setupReport {
	var r setupReport
	cli := env.cliName()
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

	skill := agenttools.Skill(cli)
	for _, a := range agents {
		ac := agentCheck{Agent: a.label}
		path := a.skillPath(env)
		switch cur, err := os.ReadFile(path); {
		case err != nil:
			ac.Skill = problem("missing %s: run %s setup", path, cli)
		case string(cur) != skill:
			ac.Skill = problem("outdated %s: run %s setup", path, cli)
		default:
			ac.Skill = ok("%s", path)
		}
		ac.Instructions = instructionsCheck(env, a)
		ac.MCP = mcpCheck(env, a)
		r.Agents = append(r.Agents, ac)
		if ac.Skill.Status == "problem" || ac.Instructions.Status == "problem" {
			r.setupFixes = true
		}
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

func setupCaller(ctx context.Context, env Env, url, file string, shared bool) (agenttools.ContextOut, error) {
	if shared || file != "" {
		target, credentialFile, err := mcpAgentTarget(ctx, env, url, file, false)
		if err != nil {
			return agenttools.ContextOut{}, err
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
	return (&cmd{env: env, url: url}).ops().Context(ctx, agenttools.CallerArgs{})
}

func shellArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func (r setupReport) lines() []checkLine {
	out := []checkLine{r.CLI, r.Server, r.Caller}
	for _, a := range r.Agents {
		out = append(out, a.Skill, a.Instructions, a.MCP)
	}
	return out
}

func instructionsCheck(env Env, a agentTarget) checkLine {
	if a.instructions == "" {
		return info("not needed (%s loads the skill)", a.label)
	}
	path := filepath.Join(env.Home, a.instructions)
	cur, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(cur), blockBegin) {
		return info("none in %s (optional)", path)
	}
	if upsertBlock(string(cur), env.cliName()) != string(cur) {
		return problem("old Stage block in %s: run %s setup to shrink it", path, env.cliName())
	}
	return ok("%s", path)
}

// mcpCheck reads the agent's MCP config for a server named mcpName.
func mcpCheck(env Env, a agentTarget) checkLine {
	if !a.mcp {
		return info("not set by %s setup (optional)", env.cliName())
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
func groupTone(lines ...checkLine) tone {
	worst := 0
	for _, l := range lines {
		worst = max(worst, checkRank(l.Status))
	}
	switch worst {
	case 2:
		return toneWarn
	case 3:
		return toneBad
	}
	return toneOK
}

// printSetupReport prints the server group, then one group per agent: a
// heading with the group's worst glyph and a dim-labeled row per item.
// Paths under home print as ~/; check adds `setup` to the next steps.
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
			d = dim(d)
		case "note":
			d = toneWarn.paint(d)
		case "problem":
			d = toneBad.paint(d)
		}
		kv(w, label, "%s", d)
	}
	line(w, groupTone(r.Server, r.CLI, r.Caller), "%s", tilde(r.Server.Detail))
	row("cli", r.CLI)
	row("caller", r.Caller)
	for _, a := range r.Agents {
		fmt.Fprintln(w)
		line(w, groupTone(a.Skill, a.Instructions, a.MCP), "%s", a.Agent)
		row("skill", a.Skill)
		row("pointer", a.Instructions)
		row("mcp", a.MCP)
	}
	var steps []step
	if len(r.Agents) == 0 {
		fmt.Fprintln(w)
		warn(w, "No agents found (Claude Code, Codex, OpenCode)")
		steps = append(steps, step{cli + " setup --claude|--codex|--opencode", "pick agents"})
	}
	if r.Problems > 0 {
		fmt.Fprintln(w)
		line(w, toneBad, "%d problem(s)", r.Problems)
	}
	if check && r.setupFixes {
		steps = append(steps, step{cli + " setup", "install the skill and pointer"})
	}
	if len(r.mcpOptional) > 0 {
		steps = append(steps, step{cli + " setup --mcp", "optional: stdio MCP for " + strings.Join(r.mcpOptional, ", ")})
	}
	if len(steps) > 0 {
		nextSteps(w, steps...)
	}
}
