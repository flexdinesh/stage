package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/listen"
)

const agentCredentialEnv = "STAGE_AGENT_CREDENTIAL_FILE"

func (c *cmd) resolution() client.Resolution {
	if c.human {
		return client.Resolve(c.url, c.env.Getenv)
	}
	return client.ResolveAgent(c.url, c.env.Getenv)
}

// TeamEnv selects a Teams v1 team for one invocation when --team is
// absent (docs/api.md "Team selection").
const TeamEnv = "STAGE_TEAM_ID"

// parseTeam reads the command's team selection: --team, else
// STAGE_TEAM_ID. It is client-local and sent per request.
func (c *cmd) parseTeam() error {
	if c.teamFlag == nil {
		return nil
	}
	raw, source := strings.TrimSpace(*c.teamFlag), "--team"
	if !c.set("team") {
		raw, source = strings.TrimSpace(c.env.Getenv(TeamEnv)), TeamEnv
	}
	if raw == "" {
		return nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return Usagef("%s: want one positive team ID, got %q", source, raw)
	}
	c.teamID = id
	return nil
}

// teamHint is the next step for a team refusal (docs/api.md "Team
// selection"); never a fallback to another team or a person's session.
func teamHint(code string) string {
	switch code {
	case "team_required":
		return "Choose a team: pass --team ID or set " + TeamEnv + " (stage auth teams --human lists yours)."
	case "team_forbidden":
		return "Stage refused this team. Check it with stage auth teams; a new team needs its invitation accepted (stage auth teams accept), a removed one needs a new invitation, and an agent credential from before teams or for a team you left needs stage auth agent rotate --team ID."
	case "agent_credential_team":
		return "Use an agent credential for this machine's team, or that team's own agent socket."
	}
	return ""
}

// explicitAddress reports whether the caller chose an address (--url,
// STAGE_AGENT_URL or STAGE_URL) rather than a default.
func (c *cmd) explicitAddress() bool {
	return c.url != "" || c.env.Getenv(client.AgentURLEnv) != "" || c.env.Getenv(URLEnv) != ""
}

func (c *cmd) apiClient() *client.Client {
	res := c.resolution()
	if c.human {
		cl := client.New(res.URL)
		path, err := sessionPath(c.env, res.URL)
		human := cl.WithCredential(func() (client.Credential, error) {
			return requiredHuman(path, err)
		})
		if c.teamID == 0 {
			return human
		}
		return checkedTeam(human, c.teamID)
	}
	path := c.env.Getenv(agentCredentialEnv)
	if path == "" {
		return client.New(res.URL).WithTeam(c.teamID)
	}
	// A team-bound credential names its own address: use it unless the
	// caller chose one, and refuse a different private socket rather than
	// silently acting as that machine in its team.
	cred, readErr := readCredential(path, contract.SessionAgent)
	bound := readErr == nil && cred.TeamID != 0
	if bound && !c.explicitAddress() {
		res.URL = cred.Target
	}
	if bound && c.teamID != 0 && c.teamID != cred.TeamID {
		return client.Failing(res.URL, fmt.Errorf("--team %d: the agent credential in %s is bound to team %d. Use that team's credential", c.teamID, agentCredentialEnv, cred.TeamID))
	}
	team := c.teamID
	if bound {
		team = cred.TeamID
	}
	if strings.HasPrefix(res.URL, "unix:") {
		if !bound {
			// Unbound credentials never travel to a socket: the socket
			// acts as its machine agent (Team work only, #902).
			return client.New(res.URL).WithTeam(team)
		}
		if target, err := client.CredentialTarget(res.URL); err != nil || target != cred.Target {
			return client.Failing(res.URL, fmt.Errorf("the agent credential in %s is for %s. Select that address or unset %s", agentCredentialEnv, cred.Target, agentCredentialEnv))
		}
	}
	return client.New(res.URL).WithTeam(team).WithCredential(pinnedCredential(path))
}

// checkedTeam selects team on a person's client after checking it once
// with GET /api/teams/{teamId} (#892): a stale or unknown selection fails
// before any product request, and is never replaced by another team.
func checkedTeam(human *client.Client, team int64) *client.Client {
	var once sync.Once
	var checkErr error
	load := func() (client.Credential, error) {
		once.Do(func() {
			_, checkErr = human.CheckTeam(context.Background(), team)
			switch {
			case client.IsStatus(checkErr, http.StatusNotFound):
				checkErr = fmt.Errorf("--team %d: this Stage server has no teams. Drop --team and %s", team, TeamEnv)
			case client.IsStatus(checkErr, http.StatusForbidden):
				checkErr = fmt.Errorf("--team %d: you are not an active member of that team. Accept its invitation (stage auth teams accept), ask for a new one, or sign in again; stage auth teams lists yours", team)
			}
		})
		if checkErr != nil {
			return client.Credential{}, checkErr
		}
		return human.LoadCredential()
	}
	return human.WithTeam(team).WithCredential(load)
}

// pinnedCredential loads the agent credential file per request, so a
// running stdio MCP process sees rotations, but pins the first identity
// (installation, account, team, address) for the process lifetime: a
// replaced file naming another identity is refused (#902).
func pinnedCredential(path string) func() (client.Credential, error) {
	var mu sync.Mutex
	var pinned *client.Identity
	return func() (client.Credential, error) {
		cred, err := readCredential(path, contract.SessionAgent)
		if err != nil {
			return cred, err
		}
		mu.Lock()
		defer mu.Unlock()
		id := cred.Identity()
		if pinned == nil {
			pinned = &id
		} else if *pinned != id {
			return client.Credential{}, errors.New("the Stage agent credential file now names a different installation, account, team or address. Restart the agent to use it")
		}
		return cred, nil
	}
}

func requiredHuman(path string, pathErr error) (client.Credential, error) {
	if pathErr != nil {
		return client.Credential{}, pathErr
	}
	cred, err := readCredential(path, contract.SessionCLI)
	if errors.Is(err, fs.ErrNotExist) {
		return client.Credential{}, errors.New("no CLI session saved for this address. Run stage auth login with the same --url")
	}
	return cred, err
}

func sessionPath(env Env, rawURL string) (string, error) {
	target, err := client.CredentialTarget(rawURL)
	if err != nil {
		return "", err
	}
	cfg := env.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(cfg) {
		if !filepath.IsAbs(env.Home) {
			return "", errors.New("set HOME or XDG_CONFIG_HOME to an absolute path for Stage CLI sessions")
		}
		cfg = filepath.Join(env.Home, ".config")
	}
	sum := sha256.Sum256([]byte(target))
	return filepath.Join(cfg, buildinfo.Identity, "cli", fmt.Sprintf("%x.json", sum)), nil
}

func credentialFileInfo(info fs.FileInfo, dir bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() || info.Mode().Perm()&0o077 != 0 {
		return false
	}
	if dir {
		return info.IsDir()
	}
	return info.Mode().IsRegular()
}

func readCredential(path string, audience contract.SessionAudience) (client.Credential, error) {
	var cred client.Credential
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return cred, err
	}
	if !credentialFileInfo(dir, true) {
		return cred, errors.New("Stage credentials need a directory owned by you with mode 0700")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return cred, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return cred, err
	}
	if !credentialFileInfo(info, false) || info.Size() > 8192 {
		return cred, errors.New("Stage credentials need a regular file owned by you with mode 0600")
	}
	b, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return cred, err
	}
	if len(b) > 8192 || json.Unmarshal(b, &cred) != nil {
		return cred, errors.New("invalid Stage credential file")
	}
	return cred, cred.Validate(audience)
}

// prepareCredential checks the existing destination before any server-side
// rotation. An existing file must contain the intended credential type.
func prepareCredential(path string, audience contract.SessionAudience) error {
	if err := listen.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	_, err := readCredential(path, audience)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func writeCredential(path string, cred client.Credential) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".stage-credential-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(cred); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
