package packages

import (
	"context"
	"strings"

	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// GitHub is the GitHub CLI.
var GitHub = Package{
	ID: "gh", Name: "GitHub CLI", Maker: "GitHub", Bin: "gh",
	Note:    "GitHub has no installer that works without root, so this also installs mise, which manages it.",
	Install: "curl -fsSL https://mise.run | sh && ~/.local/bin/mise use -g gh",
	Update:  updateGitHub,
	SignIn: &SignIn{
		// With a terminal gh opens a menu of arrow keys, which the runner
		// can't answer.
		Command: "{bin} auth login --web --hostname github.com --git-protocol https </dev/null 2>&1 | cat",
		How:     Device, Host: "github.com", Code: `\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`,
		SignedIn: gitHubSignedIn,
	},
}

// updateGitHub: mise updates only the copy it installed.
func updateGitHub(bin string, tools toolpath.Tools) string {
	mise, err := tools.LookPath("mise")
	if err != nil || !strings.Contains(bin, "/mise/") {
		return ""
	}
	return Quote(mise) + " upgrade gh"
}

// gitHubSignedIn asks for the token and discards it: unlike `gh auth status`
// this needs no network. gh refreshes an expiring token here unless told not
// to, and loses the sign-in when that is cut off. Older versions, without the
// option, never refresh.
func gitHubSignedIn(ctx context.Context, c CLI) (bool, error) {
	args := []string{"auth", "token", "--hostname", "github.com"}
	help, err := c.Output(ctx, "auth", "token", "--help")
	if err != nil {
		return false, err
	}
	if strings.Contains(help, "--no-refresh") {
		args = append(args, "--no-refresh")
	}
	return c.Succeeds(ctx, args...)
}
