package backfill

import (
	"context"
	"errors"
	"time"
)

// TeamScopes is migration 0085: every pre-Teams record scoped to the default
// team (docs/adr/0033-teams-v1.md, docs/storage.md "Team scopes"). The Teams
// reconciliation (#911) reruns the same phases.
var TeamScopes = Step{Version: 85, Name: "team_scopes"}

// LegacyOwner is the account that owns every legacy machine registration:
// the installation's initial administrator (user 1). A legacy team-wide
// grant keeps every member's prior access.
const LegacyOwner int64 = 1

// ErrNoDefaultTeam: the default team (migration 0081) is missing.
var ErrNoDefaultTeam = errors.New("team scopes: the installation has no default team")

// ScopePhase is one set-based step of the scope mapping. Each phase only
// inserts missing scope rows, fills a NULL link copy whose parent scope
// matches, or rebuilds rows derived from legacy state (origin 'legacy'). No
// phase widens an existing scope: visibility, owner and explicit grants are
// never changed, and a registration gets its legacy grant at most once.
type ScopePhase string

const (
	// PhaseProjects scopes every project to the default team.
	PhaseProjects ScopePhase = "projects"
	// PhaseRegistrations maps every machine to a legacy registration of the
	// default team owned by LegacyOwner, removed machines included; the
	// identity key is the machine's fingerprint unless the team already
	// holds it.
	PhaseRegistrations ScopePhase = "registrations"
	// PhaseLegacyGrants issues one team-wide legacy grant to each legacy
	// registration that never had one (legacy_access_at), then stamps it.
	PhaseLegacyGrants ScopePhase = "legacy_grants"
	// PhaseIdentities resyncs a legacy registration's identity key with its
	// machine's fingerprint (legacy join, restore and clear), when the team
	// does not already hold that key.
	PhaseIdentities ScopePhase = "identities"
	// PhaseConnections scopes every connection to its registration's team.
	PhaseConnections ScopePhase = "connections"
	// PhasePairingCodes binds every unredeemed code to its target's team (or
	// the default team) and its issuer.
	PhasePairingCodes ScopePhase = "pairing_codes"
	// PhaseEnrollmentKeys binds every enrollment key to the default team and
	// its issuer.
	PhaseEnrollmentKeys ScopePhase = "enrollment_keys"
	// PhaseTrees scopes every tree to the default team, Team visibility.
	PhaseTrees ScopePhase = "trees"
	// PhaseSchedules scopes every schedule to its project's team, Team
	// visibility, automation unknown.
	PhaseSchedules ScopePhase = "schedules"
	// PhaseTasks scopes every task to its project's team; a member of a tree
	// of that team takes the tree's visibility and owner, any other task is
	// Team. Tree and schedule links are copied only when their team matches.
	PhaseTasks ScopePhase = "tasks"
	// PhaseTaskLinks fills NULL tree and schedule link copies (legacy joins)
	// whose parent scope matches.
	PhaseTaskLinks ScopePhase = "task_links"
	// PhaseNeeds scopes needs whose two ends share team, visibility and owner.
	PhaseNeeds ScopePhase = "needs"
	// PhaseHandoffs scopes handoffs whose source shares the target's team.
	PhaseHandoffs ScopePhase = "handoffs"
	// PhaseBindings scopes bindings whose project and connection share a team.
	PhaseBindings ScopePhase = "bindings"
	// PhaseExternalProjects scopes external projects to their connection's
	// team when their group and historical projects (if any) are in it, and
	// fills NULL group and historical link copies that match.
	PhaseExternalProjects ScopePhase = "external_projects"
	// PhaseDismissals scopes merge dismissals whose two projects share a team.
	PhaseDismissals ScopePhase = "dismissals"
	// PhaseNotifications scopes notifications from their subject (task, then
	// tree, then schedule); one without any subject goes to the default team,
	// Team visibility. One whose subject is unscoped stays unscoped.
	PhaseNotifications ScopePhase = "notifications"
	// PhasePushSubscriptions binds every unbound device to the default team.
	PhasePushSubscriptions ScopePhase = "push_subscriptions"
	// PhaseTeamSnippets mirrors legacy snippets into the default team (or
	// their project's team): inserts missing mirrors, updates changed ones
	// and deletes mirrors whose legacy snippet is gone. A name already taken
	// in the team by another row is left alone.
	PhaseTeamSnippets ScopePhase = "team_snippets"
	// PhaseTeamDefaultConnection mirrors preferences.default_connection_id
	// into the default team unless the team chose its own.
	PhaseTeamDefaultConnection ScopePhase = "team_default_connection"
	// PhaseTeamNotificationPreferences mirrors each member's legacy
	// notification filter into the default team unless the member chose a
	// team filter.
	PhaseTeamNotificationPreferences ScopePhase = "team_notification_preferences"
)

// ScopePhases is the phase order: parents before children.
var ScopePhases = []ScopePhase{
	PhaseProjects, PhaseRegistrations, PhaseLegacyGrants, PhaseIdentities,
	PhaseConnections, PhasePairingCodes, PhaseEnrollmentKeys, PhaseTrees, PhaseSchedules,
	PhaseTasks, PhaseTaskLinks, PhaseNeeds, PhaseHandoffs, PhaseBindings,
	PhaseExternalProjects, PhaseDismissals, PhaseNotifications,
	PhasePushSubscriptions, PhaseTeamSnippets, PhaseTeamDefaultConnection,
	PhaseTeamNotificationPreferences,
}

// ScopeCheck counts rows a mapping pass could not resolve. They stay
// unscoped (or unlinked) and quarantined from scoped reads until fixed.
type ScopeCheck string

const (
	CheckProjects       ScopeCheck = "projects"
	CheckMachines       ScopeCheck = "machines"
	CheckConnections    ScopeCheck = "connections"
	CheckTrees          ScopeCheck = "trees"
	CheckSchedules      ScopeCheck = "schedules"
	CheckTasks          ScopeCheck = "tasks"
	CheckTaskTreeLinks  ScopeCheck = "task_tree_links"
	CheckTaskSchedules  ScopeCheck = "task_schedule_links"
	CheckNeeds          ScopeCheck = "needs"
	CheckHandoffs       ScopeCheck = "handoffs"
	CheckBindings       ScopeCheck = "bindings"
	CheckExternal       ScopeCheck = "external_projects"
	CheckDismissals     ScopeCheck = "dismissals"
	CheckJournal        ScopeCheck = "journal_entries"
	CheckNotifications  ScopeCheck = "notifications"
	CheckStagedFiles    ScopeCheck = "staged_attachments"
	CheckSnippets       ScopeCheck = "snippets"
	CheckPairingCodes   ScopeCheck = "pairing_codes"
	CheckEnrollmentKeys ScopeCheck = "enrollment_keys"
	CheckRegistrationID ScopeCheck = "registration_identities"
)

// ScopeChecks lists every check in report order.
var ScopeChecks = []ScopeCheck{
	CheckProjects, CheckMachines, CheckConnections, CheckTrees, CheckSchedules,
	CheckTasks, CheckTaskTreeLinks, CheckTaskSchedules, CheckNeeds,
	CheckHandoffs, CheckBindings, CheckExternal, CheckDismissals,
	CheckJournal, CheckNotifications, CheckStagedFiles, CheckSnippets,
	CheckPairingCodes, CheckEnrollmentKeys, CheckRegistrationID,
}

// ScopeReport is one pass: rows each phase changed and rows each check left
// unresolved.
type ScopeReport struct {
	Changed     map[ScopePhase]int64
	Quarantined map[ScopeCheck]int64
}

// QuarantinedTotal sums the unresolved rows.
func (r ScopeReport) QuarantinedTotal() int64 {
	var n int64
	for _, v := range r.Quarantined {
		n += v
	}
	return n
}

// TeamScopesPort is the query port of the scope mapping. The migration and
// Store.ReconcileTeamScopes each implement it inside their own transaction.
type TeamScopesPort interface {
	// DefaultTeamID is the installation's default team, ok false before one
	// exists.
	DefaultTeamID(ctx context.Context) (id int64, ok bool, err error)
	// ApplyScopePhase runs phase for the default team and reports the rows
	// it changed.
	ApplyScopePhase(ctx context.Context, phase ScopePhase, team int64, at time.Time) (int64, error)
	// CountQuarantined counts the rows check finds unresolved.
	CountQuarantined(ctx context.Context, check ScopeCheck) (int64, error)
}

// MapTeamScopes runs every phase in order, then every check. Repeating it
// converges: a second pass changes nothing.
func MapTeamScopes(ctx context.Context, p TeamScopesPort, at time.Time) (ScopeReport, error) {
	rep := ScopeReport{Changed: map[ScopePhase]int64{}, Quarantined: map[ScopeCheck]int64{}}
	team, ok, err := p.DefaultTeamID(ctx)
	if err != nil {
		return rep, err
	}
	if !ok {
		return rep, ErrNoDefaultTeam
	}
	for _, phase := range ScopePhases {
		n, err := p.ApplyScopePhase(ctx, phase, team, at)
		if err != nil {
			return rep, err
		}
		rep.Changed[phase] = n
	}
	for _, check := range ScopeChecks {
		n, err := p.CountQuarantined(ctx, check)
		if err != nil {
			return rep, err
		}
		rep.Quarantined[check] = n
	}
	return rep, nil
}
