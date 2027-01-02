package opencodesetup

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/opencode"
	"github.com/flexdinesh/stage/server/internal/packages"
)

var openCodePackage = packages.Package{
	ID: opencode.Kind, Name: "OpenCode", Maker: "OpenCode", Kind: opencode.Kind, Bin: "opencode",
	Note:      "Installs for this user only, no root. It may add a line to the shell's startup file.",
	Install:   "curl -fsSL https://opencode.ai/v2/install | bash",
	Installed: ".opencode/bin/opencode",
	Start: &packages.Start{
		Command: "{bin} service start",
		// A registration that is missing, or that nothing answers for, is a
		// stopped service.
		Running: func(ctx context.Context, _ packages.CLI) (bool, error) {
			reg, err := opencode.ReadRegistration()
			if err != nil {
				return false, nil
			}
			_, err = opencode.Probe(ctx, reg)
			return err == nil, ctx.Err()
		},
	},
}
