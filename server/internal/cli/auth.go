package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/filelock"
)

func runAuth(ctx context.Context, env Env, args []string) error {
	action, args := verb(args, "")
	switch action {
	case "agent":
		action, args = verb(args, "")
		if action != "rotate" && action != "revoke" {
			return Usagef("auth agent: use rotate or revoke")
		}
	case "teams":
		if sub, rest := verb(args, ""); sub == "accept" {
			action, args = "accept", rest
		} else if sub != "" {
			return Usagef("auth teams: use accept or no verb")
		}
	case "login", "logout", "whoami":
	default:
		return Usagef("auth: use login, logout, whoami, teams, or agent")
	}
	c := newCmd(env, "auth "+action)
	var email, output, networkTarget string
	switch action {
	case "login":
		c.fs.StringVar(&email, "email", "", "account email")
	case "rotate":
		c.fs.StringVar(&output, "out", "", "private file for the agent credential")
		c.fs.StringVar(&networkTarget, "target", "", "Stage address the agent will use")
	}
	if action == "rotate" || action == "revoke" {
		c.teamFlag = c.fs.String("team", "", "Teams v1 team the agent credential is bound to (env "+TeamEnv+")")
	}
	if err := c.parse(args); err != nil {
		return err
	}
	if len(c.pos) != 0 {
		return Usagef("auth %s: unexpected argument", action)
	}
	raw := client.Resolve(c.url, env.Getenv).URL
	target, err := client.CredentialTarget(raw)
	if err != nil {
		return errors.New("choose a Stage address using HTTPS, loopback HTTP, or an absolute Unix socket")
	}
	path, err := sessionPath(env, target)
	if err != nil {
		return err
	}
	cl := client.New(target)
	if action == "login" {
		if strings.TrimSpace(email) == "" {
			return Usagef("auth login: pass --email EMAIL")
		}
		return login(ctx, env, cl, path, strings.TrimSpace(email))
	}
	if action == "logout" {
		return logout(ctx, env, cl, path)
	}
	cred, err := requiredHuman(path, nil)
	if err != nil {
		return err
	}
	if cred.Target != target {
		return errors.New("saved CLI session is for a different Stage address")
	}
	human := cl.WithCredential(func() (client.Credential, error) { return cred, nil })
	switch action {
	case "whoami":
		account, err := human.Me(ctx)
		if err != nil {
			return err
		}
		return c.out(account, func(w io.Writer) {
			if account.Email != nil {
				fmt.Fprintf(w, "%s (%s) at %s\n", *account.Email, account.Role, target)
			}
		})
	case "teams":
		teams, err := human.Teams(ctx)
		if errors.Is(err, client.ErrNoTeams) {
			fmt.Fprintln(env.Stdout, "This Stage server has no teams.")
			return nil
		}
		if err != nil {
			return err
		}
		return c.out(teams, func(w io.Writer) {
			if len(teams) == 0 {
				fmt.Fprintln(w, "You are not in a team yet. Accept an invitation with stage auth teams accept.")
				return
			}
			tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tTEAM\tROLE")
			for _, t := range teams {
				fmt.Fprintf(tw, "%d\t%s\t%s\n", t.ID, t.Name, t.Role)
			}
			tw.Flush()
			fmt.Fprintf(w, "\nSelect one per command with --team ID or %s.\n", TeamEnv)
		})
	case "accept":
		token, err := inviteToken(env)
		if err != nil {
			return err
		}
		team, err := human.AcceptTeamInvite(ctx, token)
		if err != nil {
			return err
		}
		return c.out(team, func(w io.Writer) {
			fmt.Fprintf(w, "Joined %s (team %d) as %s. Select it with --team %d or %s=%d.\n", team.Name, team.ID, team.Role, team.ID, TeamEnv, team.ID)
		})
	case "revoke":
		if err := requireTeams(ctx, human, c.teamID); err != nil {
			return err
		}
		if err := human.RevokeAgent(ctx, c.teamID); err != nil {
			return err
		}
		if c.teamID != 0 {
			fmt.Fprintf(env.Stdout, "Revoked your Stage agent credential for team %d.\n", c.teamID)
			return nil
		}
		fmt.Fprintln(env.Stdout, "Revoked your Stage agent credential.")
		return nil
	default:
		if output == "" {
			return Usagef("auth agent rotate: pass --out FILE in a private directory")
		}
		if networkTarget == "" {
			networkTarget = target
		}
		if err := requireTeams(ctx, human, c.teamID); err != nil {
			return err
		}
		return rotateAgent(ctx, env, human, cred, output, networkTarget, c.teamID)
	}
}

// requireTeams refuses a team selection on a server without teams, before
// anything changes there (personal mode would ignore it).
func requireTeams(ctx context.Context, human *client.Client, team int64) error {
	if team == 0 {
		return nil
	}
	if _, err := human.CheckTeam(ctx, team); client.IsStatus(err, http.StatusNotFound) {
		return fmt.Errorf("--team %d: this Stage server has no teams. Drop --team and %s", team, TeamEnv)
	} else if err != nil {
		return err
	}
	return nil
}

// inviteToken reads a team invitation link (or its bare token) from stdin,
// never from arguments, so the single-use secret stays out of shell history.
func inviteToken(env Env) (string, error) {
	if f, ok := env.Stdin.(*os.File); ok && term.IsTerminal(f.Fd()) {
		fmt.Fprint(env.Stderr, "Invitation link: ")
	}
	line, err := bufio.NewReader(io.LimitReader(env.Stdin, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if u, err := url.Parse(line); err == nil && u.Fragment != "" {
		line = u.Fragment
	}
	line = strings.TrimPrefix(line, "token=")
	if line == "" || strings.ContainsAny(line, " /?#&=") {
		return "", Usagef("auth teams accept: paste the invitation link on stdin")
	}
	return line, nil
}

func login(ctx context.Context, env Env, c *client.Client, path, email string) error {
	status, err := c.AccessStatus(ctx)
	if err != nil {
		return fmt.Errorf("connect to Stage at %s: %w", c.BaseURL, err)
	}
	switch {
	case status.AgentOnly:
		return errors.New("use the Stage product address to sign in. The selected socket is for agents")
	case status.Mode == string(contract.AccessPending):
		return errors.New("the Stage installation owner must finish setup before you can sign in")
	case status.Mode != string(contract.AccessClaimed) || status.InstallationID == "":
		return errors.New("this Stage server has no active shared accounts")
	}
	password, err := hiddenPassword(env)
	if err != nil {
		return err
	}
	defer clear(password)
	if err := prepareCredential(path, contract.SessionCLI); err != nil {
		return err
	}
	lock, err := filelock.Acquire(path+".lock", 0o600)
	if err != nil {
		return err
	}
	defer lock.Release()
	previous, err := readCredential(path, contract.SessionCLI)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	cred, err := c.Login(ctx, status.InstallationID, email, string(password))
	if err != nil {
		return err
	}
	if previous.InstallationID == cred.InstallationID && previous.Target == cred.Target {
		if err := revokeSession(ctx, c, previous); err != nil {
			return errors.Join(err, revokeSession(ctx, c, cred))
		}
	}
	if err := writeCredential(path, cred); err != nil {
		return errors.Join(err, revokeSession(ctx, c, cred))
	}
	fmt.Fprintf(env.Stdout, "Signed in to %s. Use --human for CLI commands that need your account.\n", c.BaseURL)
	return nil
}

func hiddenPassword(env Env) ([]byte, error) {
	read := env.ReadPassword
	if read == nil {
		f, ok := env.Stdin.(*os.File)
		if !ok || !term.IsTerminal(f.Fd()) {
			return nil, errors.New("sign-in needs a terminal to read your password")
		}
		read = func() ([]byte, error) { return term.ReadPassword(f.Fd()) }
	}
	fmt.Fprint(env.Stderr, "Password: ")
	password, err := read()
	fmt.Fprintln(env.Stderr)
	return password, err
}

func logout(ctx context.Context, env Env, c *client.Client, path string) error {
	if _, err := readCredential(path, contract.SessionCLI); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(env.Stdout, "No CLI session saved for %s.\n", c.BaseURL)
		return nil
	} else if err != nil {
		return err
	}
	lock, err := filelock.Acquire(path+".lock", 0o600)
	if err != nil {
		return err
	}
	defer lock.Release()
	cred, err := readCredential(path, contract.SessionCLI)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil {
		if err := revokeSession(ctx, c, cred); err != nil {
			return fmt.Errorf("could not revoke the CLI session. Retry logout with the same Stage address: %w", err)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	fmt.Fprintf(env.Stdout, "Signed out of %s.\n", c.BaseURL)
	return nil
}

func revokeSession(ctx context.Context, c *client.Client, cred client.Credential) error {
	err := c.WithCredential(func() (client.Credential, error) { return cred, nil }).Logout(ctx)
	if client.IsStatus(err, http.StatusUnauthorized) {
		return nil // already expired or revoked
	}
	return err
}

func rotateAgent(ctx context.Context, env Env, human *client.Client, session client.Credential, path, raw string, team int64) error {
	target, err := client.CredentialTarget(raw)
	if err != nil {
		return errors.New("select the agent's HTTPS or loopback HTTP address, or a private agent socket, with --target")
	}
	socket := strings.HasPrefix(target, "unix:")
	status, err := client.New(target).AccessStatus(ctx)
	if err != nil {
		return fmt.Errorf("check the agent target: %w", err)
	}
	if status.Mode != string(contract.AccessClaimed) || status.InstallationID != session.InstallationID {
		return errors.New("the agent target must reach the same shared Stage installation as your CLI session")
	}
	switch {
	case socket && (!status.AgentOnly || !status.AgentCredentials):
		// Only a Teams v1 private agent socket admits a credential (#902).
		return errors.New("that socket does not accept agent credentials. Local agents can use the private agent socket without one, or select the product address with --target")
	case !socket && status.AgentOnly:
		return errors.New("the agent target must be the Stage product address, not an agent socket reached over the network")
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	if err := prepareCredential(path, contract.SessionAgent); err != nil {
		return err
	}
	lock, err := filelock.Acquire(path+".lock", 0o600)
	if err != nil {
		return err
	}
	defer lock.Release()
	cred, err := human.RotateAgent(ctx, team)
	if err != nil {
		return err
	}
	if cred.InstallationID != session.InstallationID {
		return errors.New("Stage installation changed during rotation")
	}
	if socket && cred.TeamID == 0 {
		return errors.New("Stage issued an unbound agent credential; agent sockets accept only team-bound ones")
	}
	cred.Target = target
	if err := writeCredential(path, cred); err != nil {
		return fmt.Errorf("Stage rotated the credential but could not save it. Fix the file and rotate again: %w", err)
	}
	scope := ""
	if cred.TeamID != 0 {
		scope = fmt.Sprintf(" bound to team %d", cred.TeamID)
	}
	fmt.Fprintf(env.Stdout, "Saved agent credential%s for %s to %s. Expires %s.\n", scope, target, path, cred.ExpiresAt.UTC().Format(time.RFC3339))
	return nil
}
