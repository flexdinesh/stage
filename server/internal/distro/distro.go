// Package distro detects the Linux distribution of the machine this process
// runs on, best effort (ADR 0032 "Distribution"). The worker and the server's
// own machine report it; Stage picks the machine's icon from it.
package distro

import (
	"regexp"
	"strings"
	"sync"
)

// Host is this machine's distribution as its os-release ID ("arch"), detected
// once per process; "" when it is not Linux, unknown, or a container, whose
// os-release names its image and not the machine.
var Host = sync.OnceValue(detect)

var validID = regexp.MustCompile(`^[a-z0-9._-]{1,64}$`)

// id reads the ID of an os-release file (os-release(5)); "" when it has none
// or a malformed one.
func id(release string) string {
	found := ""
	for line := range strings.SplitSeq(release, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "ID="); ok {
			found = strings.Trim(value, `"'`) // the last assignment wins, as in a shell
		}
	}
	if !validID.MatchString(found) {
		return ""
	}
	return found
}
