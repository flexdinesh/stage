package codexsetup

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/codex"
	"github.com/flexdinesh/stage/server/internal/packages"
)

var codexPackage = packages.Package{
	ID: codex.Kind, Name: "Codex", Maker: "OpenAI", Kind: codex.Kind, Bin: "codex",
	Note:      "Installs for this user only, no root. It may add a line to the shell's startup file.",
	Install:   "curl -fsSL https://chatgpt.com/codex/install.sh | CODEX_NON_INTERACTIVE=1 sh",
	Installed: ".local/bin/codex",
	SignIn: &packages.SignIn{
		Command: "{bin} login --device-auth", How: packages.Device, Host: "auth.openai.com", Code: `\b[A-Z0-9]{4}-[A-Z0-9]{5}\b`,
		SignedIn: func(ctx context.Context, c packages.CLI) (bool, error) {
			return c.Succeeds(ctx, "login", "status")
		},
	},
}
