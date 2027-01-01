package install

import (
	"path/filepath"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
)

// Skill manages the Stage skill of this installation's agents. exe is the
// running binary; has looks a command up on PATH.
func Skill(d Deps, exe string, has func(string) bool) *agentskill.Manager {
	return &agentskill.Manager{
		Home:   d.Home,
		CLI:    CLIName(d.Home, d.Identity),
		Record: filepath.Join(RootFor(d.Platform, d.Identity), "skill.json"),
		Has:    has,
		Managed: func() bool {
			rec := Lookup(d, exe)
			return rec != nil && rec.Version == buildinfo.Version
		},
	}
}
