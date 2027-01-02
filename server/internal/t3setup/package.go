package t3setup

import (
	"context"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/t3"
)

var t3Package = packages.Package{
	ID: t3.Kind, Name: "T3 Code", Maker: "T3", Kind: t3.Kind, Bin: "t3",
	Note:      "Installs for this user only, no root.",
	Install:   "curl -fsSL https://t3.codes/install.sh | sh",
	Installed: ".local/bin/t3",
	Start: &packages.Start{
		Command: "{bin} service install",
		// `t3 service status` creates and cleans T3's data folder, and says
		// whether the service is installed, not whether it runs.
		Running: func(ctx context.Context, _ packages.CLI) (bool, error) {
			return t3.ProbeURL(ctx, http.DefaultClient, DefaultT3URL).Reachable, ctx.Err()
		},
	},
}
