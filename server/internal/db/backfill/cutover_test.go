package backfill

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeCutover is a CutoverPort over counters: passes[i] is what the i-th
// scope mapping pass reports per check (the last entry repeats).
type fakeCutover struct {
	reconciled bool
	hasTeam    bool
	locked     bool
	marked     bool
	mapped     int
	scopePass  int
	passes     []map[ScopeCheck]int64
	changes    []int64
}

func (f *fakeCutover) DefaultTeamID(context.Context) (int64, bool, error) {
	return 1, f.hasTeam, nil
}

func (f *fakeCutover) CreateDefaultTeam(context.Context, string, time.Time) (int64, error) {
	f.hasTeam = true
	return 1, nil
}

func (f *fakeCutover) Accounts(context.Context) ([]Account, error) {
	return []Account{{ID: 1, Role: "admin"}}, nil
}

func (f *fakeCutover) PutDefaultMembership(context.Context, int64, int64, string, time.Time) error {
	f.mapped++
	return nil
}

func (f *fakeCutover) BindUnscopedInvites(context.Context, int64, time.Time) error { return nil }

func (f *fakeCutover) pass() int { return min(f.scopePass, len(f.passes)-1) }

func (f *fakeCutover) ApplyScopePhase(_ context.Context, phase ScopePhase, _ int64, _ time.Time) (int64, error) {
	if phase != ScopePhases[0] {
		return 0, nil
	}
	return f.changes[min(f.scopePass, len(f.changes)-1)], nil
}

func (f *fakeCutover) CountQuarantined(_ context.Context, check ScopeCheck) (int64, error) {
	n := f.passes[f.pass()][check]
	if check == ScopeChecks[len(ScopeChecks)-1] {
		f.scopePass++
	}
	return n, nil
}

func (f *fakeCutover) LockInstallation(context.Context) error {
	f.locked = true
	return nil
}

func (f *fakeCutover) Reconciled(context.Context) (bool, error) { return f.reconciled, nil }

func (f *fakeCutover) MarkReconciled(context.Context, time.Time) error {
	f.marked = true
	return nil
}

func TestCutover(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)

	t.Run("maps and marks; a staged upload does not stop it", func(t *testing.T) {
		f := &fakeCutover{hasTeam: true, passes: []map[ScopeCheck]int64{{CheckStagedFiles: 2}}, changes: []int64{0}}
		if err := Cutover(ctx, f, at); err != nil {
			t.Fatal(err)
		}
		if !f.locked || !f.marked || f.mapped != 1 || f.scopePass != 1 {
			t.Fatalf("locked %v marked %v mapped %d passes %d", f.locked, f.marked, f.mapped, f.scopePass)
		}
	})

	t.Run("already reconciled: verifies only", func(t *testing.T) {
		f := &fakeCutover{reconciled: true, hasTeam: true}
		if err := Cutover(ctx, f, at); err != nil || f.marked || f.mapped != 0 || f.scopePass != 0 {
			t.Fatalf("err %v marked %v mapped %d passes %d", err, f.marked, f.mapped, f.scopePass)
		}
		f.hasTeam = false
		if err := Cutover(ctx, f, at); !errors.Is(err, ErrNoDefaultTeam) {
			t.Fatalf("reconciled without a default team = %v", err)
		}
	})

	t.Run("a later pass takes keys an earlier pass freed", func(t *testing.T) {
		f := &fakeCutover{hasTeam: true, passes: []map[ScopeCheck]int64{{CheckRegistrationID: 1}, {}}, changes: []int64{1, 1}}
		if err := Cutover(ctx, f, at); err != nil || !f.marked || f.scopePass != 2 {
			t.Fatalf("err %v marked %v passes %d", err, f.marked, f.scopePass)
		}
	})

	t.Run("blocking rows stop it, named by check and count", func(t *testing.T) {
		f := &fakeCutover{hasTeam: true, passes: []map[ScopeCheck]int64{{CheckJournal: 2, CheckStagedFiles: 5, CheckProjects: 1}}, changes: []int64{3, 0}}
		err := Cutover(ctx, f, at)
		var cut *CutoverError
		if !errors.As(err, &cut) || f.marked {
			t.Fatalf("err %v marked %v", err, f.marked)
		}
		if want := []Unscoped{{CheckProjects, 1}, {CheckJournal, 2}}; !slices.Equal(cut.Unscoped, want) {
			t.Fatalf("unscoped %+v, want %+v", cut.Unscoped, want)
		}
		if f.scopePass != 2 {
			t.Fatalf("passes %d, want 2 (the second changed nothing)", f.scopePass)
		}
		msg := err.Error()
		for _, part := range []string{"migration 0088", "projects 1, journal_entries 2", "schema 87", "docs/storage.md#teams-cutover"} {
			if !strings.Contains(msg, part) {
				t.Errorf("message %q lacks %q", msg, part)
			}
		}
		if strings.Contains(msg, "staged_attachments") {
			t.Errorf("message names a tolerated check: %q", msg)
		}
		wrapped := errors.Join(errors.New("partial migration"), err)
		if got := Surface(wrapped); got != error(cut) {
			t.Fatalf("Surface = %v, want the cutover error", got)
		}
	})
}
