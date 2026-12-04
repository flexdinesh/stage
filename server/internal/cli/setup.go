package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// Instruction block markers (setup instructions replaces between them).
const (
	blockBegin = "<!-- stage:begin -->"
	blockEnd   = "<!-- stage:end -->"
)

// mcpName is the MCP server name registered with agents (the harness
// setups probe it for their Stage MCP facts).
const mcpName = harness.StageMCPName

func runSetup(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "")
	switch v {
	case "":
		return setupAgents(ctx, env, rest)
	case "mcp":
		return setupMCP(ctx, env, rest)
	case "instructions":
		return setupInstructions(env, rest)
	case "skill":
		return setupSkill(env, rest)
	}
	return usagef("setup: want no verb, skill, mcp or instructions")
}

// setupMCP registers the stdio server (or the HTTP endpoint with --http) in
// Claude Code (user scope) and Codex. Default: both.
func setupMCP(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "setup mcp")
	var claude, codex, http bool
	var credentialFile string
	c.fs.BoolVar(&claude, "claude", false, "Claude Code")
	c.fs.BoolVar(&codex, "codex", false, "Codex")
	c.fs.BoolVar(&http, "http", false, "register the server's HTTP /mcp endpoint instead of stdio")
	c.fs.StringVar(&credentialFile, "credential-file", "", "private agent credential file for network stdio MCP")
	var profile string
	c.fs.StringVar(&profile, "profile", "", "tool profile: full (default) or runner")
	if err := c.parse(args); err != nil {
		return err
	}
	p, err := agenttools.ParseProfile(profile)
	if err != nil {
		return usagef("setup mcp: %v", err)
	}
	if !claude && !codex {
		claude, codex = true, true
	}
	if len(c.pos) != 0 {
		return usagef("setup mcp: unexpected argument")
	}
	base := c.url
	if base == "" {
		base = env.Getenv(URLEnv)
	}
	target, file, err := mcpAgentTarget(ctx, env, c.url, credentialFile, http)
	if err != nil {
		return err
	}
	// Pass an explicit non-default server URL to the stdio server; without
	// one it resolves the server itself (default socket, else DefaultURL).
	var urlEnv []string
	if base != "" && strings.TrimRight(base, "/") != client.DefaultURL {
		urlEnv = []string{URLEnv + "=" + base}
	}
	if base == "" && http {
		if r := client.Resolve("", env.Getenv); r.Source == "default socket" {
			return usagef("setup mcp --http: the server is on a unix socket (%s); agents need an http(s) URL: pass --url, or use stdio", r.URL)
		}
	}
	if base == "" {
		base = client.DefaultURL
	}
	if http && strings.HasPrefix(base, "unix:") {
		return usagef("setup mcp --http: %s is a unix socket; agents need an http(s) URL (use stdio)", base)
	}
	endpoint := strings.TrimRight(base, "/") + "/mcp"
	stdio := []string{env.Executable, "mcp"}
	if p != agenttools.ProfileFull {
		endpoint += "?profile=" + string(p)
		stdio = append(stdio, "--profile", string(p))
	}
	if target != "" {
		stdio = append(stdio, "--url", target)
		urlEnv = nil
	}
	if file != "" {
		urlEnv = append(urlEnv, agentCredentialEnv+"="+file)
	}
	var errs []error
	if claude {
		_ = env.Exec("claude", "mcp", "remove", "--scope", "user", mcpName) // re-register
		args := []string{"mcp", "add", "--scope", "user"}
		if http {
			args = append(args, "--transport", "http", mcpName, endpoint)
		} else {
			for _, e := range urlEnv {
				args = append(args, "-e", e)
			}
			args = append(args, mcpName, "--")
			args = append(args, stdio...)
		}
		errs = append(errs, register(env, "claude", args))
	}
	if codex {
		_ = env.Exec("codex", "mcp", "remove", mcpName)
		args := []string{"mcp", "add", mcpName}
		if http {
			args = append(args, "--url", endpoint)
		} else {
			for _, e := range urlEnv {
				args = append(args, "--env", e)
			}
			args = append(args, "--")
			args = append(args, stdio...)
		}
		errs = append(errs, register(env, "codex", args))
	}
	return errors.Join(errs...)
}

// mcpAgentTarget selects a verified shared endpoint. An unreachable or
// older server can still be configured with the personal setup syntax.
func mcpAgentTarget(ctx context.Context, env Env, raw, file string, directHTTP bool) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	res := client.ResolveAgent(raw, env.Getenv)
	if directHTTP {
		res = client.Resolve(raw, env.Getenv)
	}
	status, _ := client.New(res.URL).AccessStatus(ctx)
	if file == "" && !strings.HasPrefix(res.URL, "unix:") {
		file = env.Getenv(agentCredentialEnv)
	}
	if file != "" {
		if directHTTP {
			return "", "", usagef("setup mcp --http: configure the agent bearer in your HTTP MCP client's secret settings, or use stdio with --credential-file")
		}
		target, err := client.CredentialTarget(res.URL)
		if err != nil || strings.HasPrefix(target, "unix:") {
			return "", "", usagef("setup mcp: select the credential file's HTTPS or loopback HTTP address with --url")
		}
		file, err = filepath.Abs(file)
		if err != nil {
			return "", "", err
		}
		cred, err := readCredential(file, store.SessionAgent)
		if err != nil {
			return "", "", err
		}
		if cred.Target != target || status.InstallationID != "" && status.InstallationID != cred.InstallationID {
			return "", "", errors.New("Stage agent credential is for a different address or installation")
		}
		if !time.Now().Before(cred.ExpiresAt) {
			return "", "", errors.New("Stage agent credential expired. Rotate it before setting up MCP")
		}
		return target, file, nil
	}
	switch {
	case directHTTP && (status.AgentOnly || status.Mode == string(store.AccessClaimed) || status.Mode == string(store.AccessPending)):
		return "", "", usagef("setup mcp --http: shared Stage requires an agent bearer. Configure it in your HTTP MCP client's secret settings, or use stdio")
	case !directHTTP && status.AgentOnly:
		return res.URL, "", nil
	case status.Mode == string(store.AccessClaimed) || status.Mode == string(store.AccessPending):
		if local, ok := client.LocalAgent(env.Getenv); ok {
			agentStatus, err := client.New(local.URL).AccessStatus(ctx)
			if err == nil && agentStatus.AgentOnly && agentStatus.InstallationID == status.InstallationID {
				return local.URL, "", nil
			}
		}
		return "", "", errors.New("shared Stage needs a private agent socket or an agent credential file. Select the socket with --url or pass --credential-file")
	default:
		return "", "", nil
	}
}

func register(env Env, tool string, args []string) error {
	if err := env.LookPath(tool); err != nil {
		warn(env.stdout(), "Skipped %s: not installed", tool)
		return nil
	}
	if err := env.Exec(tool, args...); err != nil {
		return fmt.Errorf("%s %s: %w", tool, strings.Join(args, " "), err)
	}
	success(env.stdout(), "Registered %s MCP server with %s", mcpName, tool)
	return nil
}

// instructionsBlock is the marked block written to agent instruction
// files: a pointer to the skill and the guide, so the full guide is not in
// every session's context.
func instructionsBlock(cli string) string {
	return blockBegin + "\n## stage (task queue)\n\n" +
		"Stage tracks tasks, trees, journals and schedules for agents. Use the `" + cli + "` skill, or run `" + cli + " guide` for the workflow and `" + cli + " help` for commands.\n" +
		blockEnd + "\n"
}

// upsertBlock replaces the marked block in content, or appends it.
func upsertBlock(content, cli string) string {
	block := instructionsBlock(cli)
	if i := strings.Index(content, blockBegin); i >= 0 {
		if j := strings.Index(content[i:], blockEnd); j >= 0 {
			end := i + j + len(blockEnd)
			if end < len(content) && content[end] == '\n' {
				end++
			}
			return content[:i] + block + content[end:]
		}
	}
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	if content != "" {
		content += "\n"
	}
	return content + block
}

// setupInstructions writes the guide block into the global agent
// instruction files (~/.claude/CLAUDE.md, ~/.codex/AGENTS.md; default both)
// or --file. A target whose directory does not exist is skipped.
func setupInstructions(env Env, args []string) error {
	c := newCmd(env, "setup instructions")
	var claude, codex bool
	var file string
	c.fs.BoolVar(&claude, "claude", false, "~/.claude/CLAUDE.md")
	c.fs.BoolVar(&codex, "codex", false, "~/.codex/AGENTS.md")
	c.fs.StringVar(&file, "file", "", "write this file instead")
	if err := c.parse(args); err != nil {
		return err
	}
	var targets []string
	if file != "" {
		targets = []string{file}
	} else {
		if !claude && !codex {
			claude, codex = true, true
		}
		if claude {
			targets = append(targets, filepath.Join(env.Home, ".claude", "CLAUDE.md"))
		}
		if codex {
			targets = append(targets, filepath.Join(env.Home, ".codex", "AGENTS.md"))
		}
	}
	for _, path := range targets {
		if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
			warn(env.stdout(), "Skipped %s: directory missing", path)
			continue
		}
		if err := upsertInstructions(env, path); err != nil {
			return err
		}
	}
	return nil
}

// upsertInstructions writes the instruction pointer block into path.
func upsertInstructions(env Env, path string) error {
	cur, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	next := upsertBlock(string(cur), env.cliName())
	if next == string(cur) {
		unchanged(env.stdout(), path)
		return nil
	}
	if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return err
	}
	success(env.stdout(), "Wrote %s", path)
	return nil
}

const setupUsage = `  stage setup [--claude] [--codex] [--opencode] [--mcp [--profile runner]] [--check]
                                      set up agents on this machine (default: those found): the
                                      Stage skill and an instruction pointer (--mcp: also stdio MCP for
                                      Claude Code and Codex), then check CLI, server and caller;
                                      --check writes nothing (exit 1 on problems)
  stage setup skill [--claude] [--codex] [--opencode]   the Stage skill only
  stage setup mcp [--claude] [--codex] [--http | --credential-file FILE] [--profile runner]
                                      register Stage MCP; --profile runner lists only the tools for
                                      working tasks (default full)
  stage setup instructions [--claude] [--codex] [--file PATH]
`
