package claudecodesetup

import (
	"context"
	"os"

	"github.com/flexdinesh/stage/server/internal/claudecode"
	"github.com/flexdinesh/stage/server/internal/packages"
)

var claudePackage = packages.Package{
	ID: claudecode.Kind, Name: "Claude Code", Maker: "Anthropic", Kind: claudecode.Kind, Bin: "claude",
	Note: "Installs for this user only, no root. It may add a line to the shell's startup file.",
	Find: func(look func(string) (string, error)) string {
		home, _ := os.UserHomeDir()
		return claudecode.Find("", home, look)
	},
	Install:   "curl -fsSL https://claude.ai/install.sh | bash",
	Installed: ".local/bin/claude",
	SignIn: &packages.SignIn{
		Command: "{bin} auth login", How: packages.Paste, Host: "claude.ai",
		SignedIn: func(ctx context.Context, c packages.CLI) (bool, error) {
			auth, err := claudecode.ReadAuth(ctx, &claudecode.CLI{Bin: c.Bin, Tools: c.Tools})
			return auth.LoggedIn, err
		},
	},
}
