package storetest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// Enrollment keys (ADR 0034): a reusable key joins unattended workers, and a
// worker that joins again with the same identity gets its machine back.
func init() {
	register("EnrollmentKeyLifecycle", caseEnrollmentKeyLifecycle)
	register("EnrollmentKeyRejectsBadInput", caseEnrollmentKeyRejectsBadInput)
	register("EnrollmentKeyJoinAddsMachine", caseEnrollmentKeyJoinAddsMachine)
	register("EnrollmentKeyRotatesOfflineMachine", caseEnrollmentKeyRotatesOfflineMachine)
	register("EnrollmentKeyRefusesLiveMachine", caseEnrollmentKeyRefusesLiveMachine)
	register("EnrollmentKeyRestoresRemovedMachine", caseEnrollmentKeyRestoresRemovedMachine)
	register("EnrollmentKeyMaxUsesCountsNewMachines", caseEnrollmentKeyMaxUsesCountsNewMachines)
	register("PairingCodeNeverRotates", casePairingCodeNeverRotates)
}

func newKey(t *testing.T, s *db.Store, ctx context.Context, in db.EnrollmentKeyInput) db.NewEnrollmentKey {
	t.Helper()
	k, err := s.CreateEnrollmentKey(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// keyJoin joins with key and fingerprint fp; live reports the worker
// channels that are still live.
func keyJoin(s *db.Store, ctx context.Context, key, label, fp string, live ...int64) (db.MachineGrant, error) {
	return s.RedeemJoin(ctx, db.JoinRequest{Key: key, Label: label, Version: "1.2.3", Fingerprint: fp, Live: func(m int64) bool {
		for _, id := range live {
			if id == m {
				return true
			}
		}
		return false
	}})
}

func mustKeyJoin(t *testing.T, s *db.Store, ctx context.Context, key, label, fp string) db.MachineGrant {
	t.Helper()
	g, err := keyJoin(s, ctx, key, label, fp)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func keyRow(t *testing.T, s *db.Store, ctx context.Context, id int64) db.EnrollmentKey {
	t.Helper()
	ks, err := s.ListEnrollmentKeys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		if k.ID == id {
			return k
		}
	}
	t.Fatalf("enrollment key %d not listed in %+v", id, ks)
	return db.EnrollmentKey{}
}

func authenticates(s *db.Store, ctx context.Context, token string, machine int64) bool {
	got, err := s.AuthenticateMachine(ctx, token)
	return err == nil && got == machine
}

func caseEnrollmentKeyLifecycle(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	expires := time.Now().Add(48 * time.Hour)
	uses := int64(3)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{Label: "  k8s workers ", ExpiresAt: &expires, MaxUses: &uses, UpdatePolicy: db.UpdatePolicyOff})
	if !strings.HasPrefix(k.Key, "stage_ek_") || !db.IsEnrollmentKey(k.Key) {
		t.Fatalf("key %q", k.Key)
	}
	if k.Label != "k8s workers" || k.MaxUses == nil || *k.MaxUses != 3 || k.Uses != 0 || k.UpdatePolicy != db.UpdatePolicyOff ||
		k.ExpiresAt == nil || k.ExpiresAt.Sub(expires).Abs() > time.Millisecond || k.LastUsedAt != nil || k.CreatedBy != db.ActingUser(ctx) {
		t.Fatalf("created %+v", k.EnrollmentKey)
	}
	never := newKey(t, s, ctx, db.EnrollmentKeyInput{})
	if never.ExpiresAt != nil || never.MaxUses != nil || never.UpdatePolicy != "" {
		t.Fatalf("defaults %+v", never.EnrollmentKey)
	}
	ks, err := s.ListEnrollmentKeys(ctx)
	if err != nil || len(ks) != 2 || ks[0].ID != never.ID || ks[1].ID != k.ID {
		t.Fatalf("listed %+v, %v; want newest first", ks, err)
	}
	if err := s.RevokeEnrollmentKey(ctx, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := keyJoin(s, ctx, k.Key, "box", fpA); !errors.Is(err, db.ErrInvalidEnrollmentKey) {
		t.Fatalf("revoked key joined: %v", err)
	}
	if err := s.RevokeEnrollmentKey(ctx, k.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("revoke twice: %v", err)
	}
	for name, bad := range map[string]string{
		"malformed":    "stage_ek_x",
		"wrong secret": never.Key + "x",
		"pairing code": "stage_pc_1_abc",
	} {
		if _, err := keyJoin(s, ctx, bad, "box", fpA); !errors.Is(err, db.ErrInvalidEnrollmentKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Key: never.Key}); !isInvalid(err) {
		t.Fatalf("code and key: %v", err)
	}
}

func caseEnrollmentKeyRejectsBadInput(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	past := time.Now().Add(-time.Minute)
	zero := int64(0)
	for name, in := range map[string]db.EnrollmentKeyInput{
		"past expiry": {ExpiresAt: &past},
		"no uses":     {MaxUses: &zero},
		"bad policy":  {UpdatePolicy: "weekly"},
		"long label":  {Label: strings.Repeat("k", db.MaxEnrollmentKeyLabel+1)},
	} {
		if _, err := s.CreateEnrollmentKey(ctx, in); !isInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if ks, err := s.ListEnrollmentKeys(ctx); err != nil || len(ks) != 0 {
		t.Fatalf("keys after refusals %+v, %v", ks, err)
	}
}

func caseEnrollmentKeyJoinAddsMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{UpdatePolicy: db.UpdatePolicyAuto})
	g := mustKeyJoin(t, s, ctx, k.Key, "pod-0", fpA)
	if g.Restored || g.Rotated || g.Label != "pod-0" || g.MachineID <= db.LocalMachine {
		t.Fatalf("join %+v", g)
	}
	m, err := s.GetMachineInfo(ctx, g.MachineID)
	if err != nil || m.UpdatePolicy != db.UpdatePolicyAuto || m.Version != "1.2.3" || m.CreatedBy != k.CreatedBy {
		t.Fatalf("machine %+v, %v", m, err)
	}
	if !authenticates(s, ctx, g.Token, g.MachineID) {
		t.Fatal("new token refused")
	}
	if row := keyRow(t, s, ctx, k.ID); row.Uses != 1 || row.LastUsedAt == nil {
		t.Fatalf("key after join %+v", row)
	}
	// No label and no fingerprint (an older worker): a new machine each time,
	// named by its id.
	a := mustKeyJoin(t, s, ctx, k.Key, "", "")
	b := mustKeyJoin(t, s, ctx, k.Key, "", "")
	if a.MachineID == b.MachineID || a.Label != "Machine "+strconv.FormatInt(a.MachineID, 10) {
		t.Fatalf("joins without fingerprint %+v, %+v", a, b)
	}
}

func caseEnrollmentKeyRotatesOfflineMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{})
	first := mustKeyJoin(t, s, ctx, k.Key, "pod-0", fpA)
	sw, err := s.SwitchInstance(ctx, first.MachineID, t3.Descriptor, "env-pod", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameMachine(ctx, first.MachineID, "builder"); err != nil {
		t.Fatal(err)
	}
	again := mustKeyJoin(t, s, ctx, k.Key, "pod-0-new", fpA)
	if !again.Rotated || again.Restored || again.MachineID != first.MachineID || again.Label != "builder" {
		t.Fatalf("rejoin %+v, want machine %d rotated, named builder", again, first.MachineID)
	}
	if authenticates(s, ctx, first.Token, first.MachineID) {
		t.Fatal("old token still works after rotation")
	}
	if !authenticates(s, ctx, again.Token, first.MachineID) {
		t.Fatal("rotated token refused")
	}
	m, err := s.GetMachineInfo(ctx, first.MachineID)
	if err != nil || len(m.Connections) != 1 || m.Connections[0].ID != sw.New {
		t.Fatalf("connections after rotation %+v, %v; want %d still active", m.Connections, err, sw.New)
	}
	if row := keyRow(t, s, ctx, k.ID); row.Uses != 1 {
		t.Fatalf("rotation used the key: %+v", row)
	}
}

func caseEnrollmentKeyRefusesLiveMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{})
	first := mustKeyJoin(t, s, ctx, k.Key, "pod-0", fpA)
	_, err := keyJoin(s, ctx, k.Key, "pod-0", fpA, first.MachineID)
	if conflictCode(err) != "machine_active" || !strings.Contains(err.Error(), "still connected") {
		t.Fatalf("join while connected: %v", err)
	}
	if !authenticates(s, ctx, first.Token, first.MachineID) {
		t.Fatal("refused join revoked the live worker's token")
	}
}

func caseEnrollmentKeyRestoresRemovedMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{})
	first := mustKeyJoin(t, s, ctx, k.Key, "pod-0", fpA)
	removeMachine(t, s, ctx, first.MachineID)
	again := mustKeyJoin(t, s, ctx, k.Key, "other", fpA)
	if !again.Restored || again.MachineID != first.MachineID || again.Label != "pod-0" {
		t.Fatalf("rejoin %+v", again)
	}
	if !listed(t, s, ctx, first.MachineID) || !authenticates(s, ctx, again.Token, first.MachineID) {
		t.Fatal("restored machine not usable")
	}
	if row := keyRow(t, s, ctx, k.ID); row.Uses != 1 {
		t.Fatalf("restore used the key: %+v", row)
	}
}

func caseEnrollmentKeyMaxUsesCountsNewMachines(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	one := int64(1)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{MaxUses: &one})
	first := mustKeyJoin(t, s, ctx, k.Key, "a", fpA)
	if _, err := keyJoin(s, ctx, k.Key, "b", fpB); conflictCode(err) != "enrollment_key_used_up" {
		t.Fatalf("second machine: %v", err)
	}
	again := mustKeyJoin(t, s, ctx, k.Key, "a", fpA)
	if again.MachineID != first.MachineID || !again.Rotated {
		t.Fatalf("re-join of a known machine %+v", again)
	}
	if row := keyRow(t, s, ctx, k.ID); row.Uses != 1 {
		t.Fatalf("uses %+v", row)
	}
}

// casePairingCodeNeverRotates: a one-time code cannot take over a joined
// machine even when its worker is gone (ADR 0032 stands for codes).
func casePairingCodeNeverRotates(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	k := newKey(t, s, ctx, db.EnrollmentKeyInput{})
	first := mustKeyJoin(t, s, ctx, k.Key, "pod-0", fpA)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.RedeemJoin(ctx, db.JoinRequest{Code: p.Code, Fingerprint: fpA, Live: func(int64) bool { return false }})
	if conflictCode(err) != "machine_active" {
		t.Fatalf("code on a joined machine: %v", err)
	}
	if !authenticates(s, ctx, first.Token, first.MachineID) {
		t.Fatal("refused code join revoked the token")
	}
}
