package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/harness"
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
	}
	return Usagef("setup: want no verb or mcp")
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
		return Usagef("setup mcp: %v", err)
	}
	if !claude && !codex {
		claude, codex = true, true
	}
	if len(c.pos) != 0 {
		return Usagef("setup mcp: unexpected argument")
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
			return Usagef("setup mcp --http: the server is on a unix socket (%s); agents need an http(s) URL: pass --url, or use stdio", r.URL)
		}
	}
	if base == "" {
		base = client.DefaultURL
	}
	if http && strings.HasPrefix(base, "unix:") {
		return Usagef("setup mcp --http: %s is a unix socket; agents need an http(s) URL (use stdio)", base)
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
	explicit := file != ""
	if file == "" {
		file = env.Getenv(agentCredentialEnv)
	}
	var bound client.Credential
	if file != "" && !directHTTP && raw == "" {
		// A team-bound credential names its own address (#902).
		if cred, err := readCredential(file, contract.SessionAgent); err == nil && cred.TeamID != 0 {
			bound, res.URL = cred, cred.Target
		}
	}
	if !explicit && bound.TeamID == 0 && strings.HasPrefix(res.URL, "unix:") {
		file = ""
	}
	status, _ := client.New(res.URL).AccessStatus(ctx)
	if file != "" {
		if directHTTP {
			return "", "", Usagef("setup mcp --http: configure the agent bearer in your HTTP MCP client's secret settings, or use stdio with --credential-file")
		}
		target, err := client.CredentialTarget(res.URL)
		if err != nil {
			return "", "", Usagef("setup mcp: select the credential file's address with --url")
		}
		file, err = filepath.Abs(file)
		if err != nil {
			return "", "", err
		}
		cred, err := readCredential(file, contract.SessionAgent)
		if err != nil {
			return "", "", err
		}
		if strings.HasPrefix(target, "unix:") && (cred.TeamID == 0 || !status.AgentOnly || !status.AgentCredentials) {
			return "", "", Usagef("setup mcp: a private agent socket takes only a team-bound agent credential on a Teams server. Select the credential's HTTPS or loopback HTTP address with --url, or rotate one for the socket with stage auth agent rotate --team ID --target unix:///path")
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
	case directHTTP && (status.AgentOnly || status.Mode == string(contract.AccessClaimed) || status.Mode == string(contract.AccessPending)):
		return "", "", Usagef("setup mcp --http: shared Stage requires an agent bearer. Configure it in your HTTP MCP client's secret settings, or use stdio")
	case !directHTTP && status.AgentOnly:
		return res.URL, "", nil
	case status.Mode == string(contract.AccessClaimed) || status.Mode == string(contract.AccessPending):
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
		Warn(env.Output(), "Skipped %s: not installed", tool)
		return nil
	}
	if err := env.Exec(tool, args...); err != nil {
		return fmt.Errorf("%s %s: %w", tool, strings.Join(args, " "), err)
	}
	Success(env.Output(), "Registered %s MCP server with %s", mcpName, tool)
	return nil
}

const setupUsage = `  stage setup [--claude] [--codex] [--opencode] [--mcp [--profile runner]] [--check]
                                      set up the agents on this machine: update their Stage skill and
                                      print the optional parts (MCP, a note for their instructions);
                                      --mcp: register stdio MCP for Claude Code and Codex; then check
                                      CLI, server, caller and MCP; --check prints only the check (exit
                                      1 on problems)
  stage skill [status] [--json]       the Stage skill in this machine's agent folders (~/.claude/skills,
                                      ~/.agents/skills), updated with Stage unless you edited it
  stage skill install|remove [--json] install replaces an edited skill (yours is kept as SKILL.md.edited);
                                      remove keeps it away until you install it again
  stage setup mcp [--claude] [--codex] [--http | --credential-file FILE] [--profile runner]
                                      register Stage MCP; --profile runner lists only the tools for
                                      working tasks (default full)
`
