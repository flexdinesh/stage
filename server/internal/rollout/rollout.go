// Package rollout holds per-server feature selections that stay internal
// until their cutover. Each value is immutable, chosen once at startup and
// passed through composition, never read from global state, configuration,
// the environment or the schema.
//
// Teams selects the Teams v1 behavior (docs/adr/0033-teams-v1.md). Its zero
// value is the legacy behavior every production path uses until the cutover
// task enables it.
package rollout

// Teams is one server's Teams v1 selection. The zero value is legacy.
type Teams struct{ enabled bool }

// EnableTeams selects the incomplete Teams v1 behavior. It is for tests
// only: boundary_test.go fails if any non-test file calls it.
func EnableTeams() Teams { return Teams{enabled: true} }

// Enabled reports whether this server selected Teams v1.
func (t Teams) Enabled() bool { return t.enabled }

func (t Teams) String() string {
	if t.enabled {
		return "teams-v1"
	}
	return "legacy"
}
