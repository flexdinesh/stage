package install

import (
	"context"
	"strings"
)

// codesignPath is macOS's own codesign, never one found on PATH.
const codesignPath = "/usr/bin/codesign"

const signFix = "install the CLI/server only with --headless, or report it"

// signApp signs the staged macOS app bundle ad hoc, unless it already
// carries a Developer ID signature (a Team ID), as a signed release would.
// Releases ship the Mac desktop unsigned (docs/release.md#macos): only the
// outer bundle is signed, so the bundled CLI keeps the manifest's sha256.
// Elsewhere, and in headless mode, it does nothing.
func signApp(ctx context.Context, d Deps, l Layout, app string) error {
	if d.GOOS != "darwin" || l.Mode != ModeDesktop {
		return nil
	}
	out, err := d.Run(ctx, nil, codesignPath, "-dv", app)
	if err == nil && hasTeamID(out) {
		d.logf("%s is signed with a Developer ID; not signing it", l.AppName)
		return nil
	}
	if out, err := d.Run(ctx, nil, codesignPath, "--force", "--sign", "-", app); err != nil {
		return wrapErr(CodeFailed, err, signFix, "could not sign %s ad hoc: %s", l.AppName, firstLine(out))
	}
	if out, err := d.Run(ctx, nil, codesignPath, "--verify", "--strict", app); err != nil {
		return wrapErr(CodeFailed, err, signFix, "%s does not verify after signing: %s", l.AppName, firstLine(out))
	}
	return nil
}

// hasTeamID reports whether `codesign -dv` output names a Team ID.
func hasTeamID(out []byte) bool {
	for line := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "TeamIdentifier="); ok {
			return v != "" && v != "not set"
		}
	}
	return false
}
