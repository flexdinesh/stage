package backfill

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// TeamsCutover is migration 0088: the one-time Teams v1 reconciliation, run
// in the migration transaction (docs/storage.md "Teams cutover"). It maps
// the accounts, invitations and records legacy paths wrote since 0081 and
// 0085 onto the default team and stamps installation_teams.reconciled_at.
var TeamsCutover = Step{Version: 88, Name: "teams_cutover"}

// CutoverTolerated lists the checks that do not stop the cutover: legacy
// staged uploads name no uploader, stay invisible to every team and expire
// (Store.SweepStagedAttachments).
var CutoverTolerated = []ScopeCheck{CheckStagedFiles}

// cutoverPasses bounds the scope mapping passes the cutover runs while a
// pass leaves blocking rows and still changes something.
const cutoverPasses = 3

// CutoverPort is the query port of the Teams cutover: the default team and
// scope mappings plus the installation lock and the reconciliation marker.
type CutoverPort interface {
	DefaultTeamPort
	TeamScopesPort
	// LockInstallation locks the installation row for the rest of the
	// transaction; it fails without the row.
	LockInstallation(ctx context.Context) error
	// Reconciled reports whether installation_teams.reconciled_at is set.
	Reconciled(ctx context.Context) (bool, error)
	// MarkReconciled stamps installation_teams.reconciled_at.
	MarkReconciled(ctx context.Context, at time.Time) error
}

// Unscoped is one quarantine check the cutover found non-zero: the check
// and its row count, never row contents.
type Unscoped struct {
	Check ScopeCheck
	Rows  int64
}

// CutoverError stops migration 0088: rows the mapping could not scope. The
// migration transaction rolls back, so nothing changed and the schema stays
// at 0087.
type CutoverError struct {
	// Unscoped lists each blocking check in ScopeChecks order.
	Unscoped []Unscoped
}

func (e *CutoverError) Error() string {
	parts := make([]string, len(e.Unscoped))
	for i, u := range e.Unscoped {
		parts[i] = fmt.Sprintf("%s %d", u.Check, u.Rows)
	}
	return fmt.Sprintf("teams cutover (migration %04d) stopped: rows the default team mapping cannot scope: %s; "+
		"nothing was changed and the database stays at schema %d; see docs/storage.md#teams-cutover",
		TeamsCutover.Version, strings.Join(parts, ", "), TeamsCutover.Version-1)
}

// Cutover is migration 0088. Under the installation lock: with the marker
// already set (an installation a Teams v1 preview server reconciled) it
// only verifies the default team exists. Otherwise it maps the default team
// (MapDefaultTeam) and the team scopes (MapTeamScopes); any non-zero check
// outside CutoverTolerated returns a *CutoverError, else it stamps the
// marker. It never recreates a membership or grant revoked after an earlier
// mapping: memberships are mapped only before the marker, and a legacy
// grant is issued once per registration (legacy_access_at).
func Cutover(ctx context.Context, p CutoverPort, at time.Time) error {
	if err := p.LockInstallation(ctx); err != nil {
		return err
	}
	done, err := p.Reconciled(ctx)
	if err != nil {
		return err
	}
	if done {
		if _, ok, err := p.DefaultTeamID(ctx); err != nil || ok {
			return err
		}
		return ErrNoDefaultTeam
	}
	if _, err := MapDefaultTeam(ctx, p, at); err != nil {
		return err
	}
	rep, err := MapTeamScopes(ctx, p, at)
	// Each phase tests its guards against its statement's snapshot, so a key
	// another row frees in the same pass (a fingerprint a legacy re-pair
	// moved, a swapped snippet name) is taken by the next pass.
	for pass := 1; err == nil && pass < cutoverPasses && cutoverBlockers(rep) != nil && changed(rep) > 0; pass++ {
		rep, err = MapTeamScopes(ctx, p, at)
	}
	if err != nil {
		return err
	}
	if e := cutoverBlockers(rep); e != nil {
		return e
	}
	return p.MarkReconciled(ctx, at)
}

func changed(rep ScopeReport) int64 {
	var n int64
	for _, v := range rep.Changed {
		n += v
	}
	return n
}

// cutoverBlockers is the *CutoverError for rep's blocking checks, nil when
// there are none.
func cutoverBlockers(rep ScopeReport) error {
	var out []Unscoped
	for _, check := range ScopeChecks {
		n := rep.Quarantined[check]
		if n == 0 || slices.Contains(CutoverTolerated, check) {
			continue
		}
		out = append(out, Unscoped{Check: check, Rows: n})
	}
	if len(out) == 0 {
		return nil
	}
	return &CutoverError{Unscoped: out}
}

// Surface returns the *CutoverError inside a migrator's error (goose wraps
// a failed Go migration in its partial-migration error), or err unchanged,
// so a stopped cutover reads as its own diagnostic.
func Surface(err error) error {
	var cut *CutoverError
	if errors.As(err, &cut) {
		return cut
	}
	return err
}
