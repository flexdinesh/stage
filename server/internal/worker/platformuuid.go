package worker

import "strings"

// platformUUID reads IOPlatformUUID from `ioreg -rd1 -c
// IOPlatformExpertDevice` output ("" when absent).
func platformUUID(ioreg string) string {
	for line := range strings.SplitSeq(ioreg, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.Trim(strings.TrimSpace(key), `"`) != "IOPlatformUUID" {
			continue
		}
		return strings.Trim(strings.TrimSpace(value), `"`)
	}
	return ""
}
