package storetest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

func init() {
	register("RedeemPairingLabels", caseRedeemPairingLabels)
	register("RedeemPairingIsSingleUse", caseRedeemPairingIsSingleUse)
	register("RedeemPairingConcurrentSingleWinner", caseRedeemPairingConcurrentSingleWinner)
	register("RedeemPairingRejectsWrongCodes", caseRedeemPairingRejectsWrongCodes)
	register("AuthenticateMachineRejectsWrongTokens", caseAuthenticateMachineRejectsWrongTokens)
	register("RenameMachine", caseRenameMachine)
	register("SetMachineUpdatePolicy", caseSetMachineUpdatePolicy)
	register("MachineUpdateAlert", caseMachineUpdateAlert)
	register("MachineColors", caseMachineColors)
	register("TeamMachineColors", caseTeamMachineColors)
	register("MachineFormFactor", caseMachineFormFactor)
	register("MachineIcon", caseMachineIcon)
	register("RevokePairing", caseRevokePairing)
	register("SetDefaultLocalLabelKeepsAGivenName", caseSetDefaultLocalLabelKeepsAGivenName)
}

// pairMachine pairs a new remote machine and returns its grant.
func pairMachine(t *testing.T, s *db.Store, ctx context.Context, label string) db.MachineGrant {
	t.Helper()
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.RedeemPairing(ctx, p.Code, label, "1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func caseRedeemPairingLabels(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, " desk ")
	if err != nil || p.Label != "desk" {
		t.Fatalf("pairing %+v %v", p, err)
	}
	if g, err := s.RedeemPairing(ctx, p.Code, "hostname", ""); err != nil || g.Label != "desk" {
		t.Fatalf("pairing label wins: %+v %v", g, err)
	}
	g := pairMachine(t, s, ctx, "")
	if g.Label != "Machine "+strconv.FormatInt(g.MachineID, 10) {
		t.Fatalf("default label %+v", g)
	}
	if _, err := s.CreatePairing(ctx, strings.Repeat("x", 101)); !isInvalid(err) {
		t.Fatalf("long label: %v", err)
	}
}

func caseRedeemPairingIsSingleUse(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemPairing(ctx, p.Code, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemPairing(ctx, p.Code, "", ""); !errors.Is(err, db.ErrInvalidPairing) {
		t.Fatalf("reuse: %v", err)
	}
	if ms, _ := s.ListMachines(ctx); len(ms) != 2 {
		t.Fatalf("machines after reuse %+v", ms)
	}
}

func caseRedeemPairingConcurrentSingleWinner(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, lost := 0, 0
	for range 8 {
		wg.Go(func() {
			_, err := s.RedeemPairing(ctx, p.Code, "", "")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.Is(err, db.ErrInvalidPairing):
				lost++
			default:
				t.Errorf("redeem: %v", err)
			}
		})
	}
	wg.Wait()
	if won != 1 || lost != 7 {
		t.Fatalf("won %d lost %d", won, lost)
	}
}

func caseRedeemPairingRejectsWrongCodes(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(strings.TrimPrefix(p.Code, "stage_pc_"), "_")
	flipped := p.Code[:len(p.Code)-1] + flip(p.Code[len(p.Code)-1])
	for name, code := range map[string]string{
		"wrong secret, same length": flipped,
		"truncated secret":          p.Code[:len(p.Code)-4],
		"longer secret":             p.Code + "a",
		"secret of another code":    "stage_pc_" + strconv.FormatInt(other.ID, 10) + "_" + secret,
		"missing secret":            "stage_pc_" + strconv.FormatInt(p.ID, 10) + "_",
		"token prefix":              "stage_mt_" + strconv.FormatInt(p.ID, 10) + "_" + secret,
		"garbage":                   "hello",
		"empty":                     "",
	} {
		if _, err := s.RedeemPairing(ctx, code, "", ""); !errors.Is(err, db.ErrInvalidPairing) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Failed attempts do not burn the code.
	if _, err := s.RedeemPairing(ctx, p.Code, "", ""); err != nil {
		t.Fatalf("valid code after failures: %v", err)
	}
}

func caseAuthenticateMachineRejectsWrongTokens(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	g := pairMachine(t, s, ctx, "a")
	h := pairMachine(t, s, ctx, "b")
	id, secret, _ := strings.Cut(strings.TrimPrefix(g.Token, db.MachineTokenPrefix), "_")
	hid, _, _ := strings.Cut(strings.TrimPrefix(h.Token, db.MachineTokenPrefix), "_")
	for name, tok := range map[string]string{
		"wrong secret, same length": g.Token[:len(g.Token)-1] + flip(g.Token[len(g.Token)-1]),
		"truncated secret":          g.Token[:len(g.Token)-4],
		"longer secret":             g.Token + "a",
		"another token's id":        db.MachineTokenPrefix + hid + "_" + secret,
		"pairing prefix":            "stage_pc_" + id + "_" + secret,
		"no id":                     db.MachineTokenPrefix + secret,
		"empty":                     "",
	} {
		if _, err := s.AuthenticateMachine(ctx, tok); !errors.Is(err, db.ErrInvalidMachineToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func caseRenameMachine(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	if err := s.RenameMachine(ctx, db.LocalMachine, "  studio  "); err != nil {
		t.Fatal(err)
	}
	if m, _ := s.GetMachineInfo(ctx, db.LocalMachine); m.Label != "studio" {
		t.Fatalf("label %q", m.Label)
	}
	if err := s.RenameMachine(ctx, db.LocalMachine, "  "); !isInvalid(err) {
		t.Fatalf("blank: %v", err)
	}
	if err := s.RenameMachine(ctx, 99, "x"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

// caseMachineUpdateAlert: each target is told once, and again after the
// alert was cleared.
func caseMachineUpdateAlert(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := pairMachine(t, s, ctx, "worker").MachineID
	for i, step := range []struct {
		target string
		told   bool
	}{{"", false}, {"1.2.0", true}, {"1.2.0", false}, {"1.3.0", true}, {"", true}, {"1.3.0", true}} {
		told, err := s.SetMachineUpdateAlert(ctx, worker, step.target)
		if err != nil || told != step.told {
			t.Fatalf("step %d (%q): told %v, %v", i, step.target, told, err)
		}
		if m, err := s.GetMachineInfo(ctx, worker); err != nil || m.UpdateAlert != step.target {
			t.Fatalf("step %d: stored %q, %v", i, m.UpdateAlert, err)
		}
	}
	if err := s.RemoveMachine(ctx, worker); err != nil {
		t.Fatal(err)
	}
	if told, err := s.SetMachineUpdateAlert(ctx, worker, "1.4.0"); err != nil || told {
		t.Fatalf("removed machine: told %v, %v", told, err)
	}
}

func caseSetMachineUpdatePolicy(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := pairMachine(t, s, ctx, "worker").MachineID
	policies := func() map[int64]string {
		t.Helper()
		ms, err := s.ListMachines(ctx)
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]string{}
		for _, m := range ms {
			got[m.ID] = m.UpdatePolicy
		}
		return got
	}
	if got := policies(); got[db.LocalMachine] != db.UpdatePolicyNotify || got[worker] != db.UpdatePolicyAuto {
		t.Fatalf("default policies %v", got)
	}
	if err := s.SetMachineUpdatePolicy(ctx, worker, db.UpdatePolicyOff); err != nil {
		t.Fatal(err)
	}
	if m, err := s.GetMachineInfo(ctx, worker); err != nil || m.UpdatePolicy != db.UpdatePolicyOff {
		t.Fatalf("worker policy %q, %v", m.UpdatePolicy, err)
	}
	if got := policies(); got[db.LocalMachine] != db.UpdatePolicyNotify {
		t.Fatalf("local policy changed: %v", got)
	}
	if err := s.SetMachineUpdatePolicy(ctx, db.LocalMachine, db.UpdatePolicyOff); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "Auto", "always"} {
		if err := s.SetMachineUpdatePolicy(ctx, worker, bad); !isInvalid(err) {
			t.Fatalf("policy %q: %v", bad, err)
		}
	}
	if m, _ := s.GetMachineInfo(ctx, worker); m.UpdatePolicy != db.UpdatePolicyOff {
		t.Fatalf("policy after rejected values %q", m.UpdatePolicy)
	}
	if err := s.SetMachineUpdatePolicy(ctx, 99, db.UpdatePolicyAuto); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.RemoveMachine(ctx, worker); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMachineUpdatePolicy(ctx, worker, db.UpdatePolicyOff); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("removed: %v", err)
	}
}

func flip(c byte) string {
	if c == 'a' {
		return "b"
	}
	return "a"
}

func isInvalid(err error) bool {
	var invalid *db.InvalidError
	return errors.As(err, &invalid)
}

func caseRevokePairing(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	p, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokePairing(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemPairing(ctx, p.Code, "", ""); !errors.Is(err, db.ErrInvalidPairing) {
		t.Fatalf("redeem after revoke: %v", err)
	}
	if _, err := s.PairingStatus(ctx, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("status after revoke: %v", err)
	}
	if err := s.RevokePairing(ctx, p.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("revoke twice: %v", err)
	}
	used, err := s.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemPairing(ctx, used.Code, "", ""); err != nil {
		t.Fatal(err)
	}
	var conflict *db.ConflictError
	if err := s.RevokePairing(ctx, used.ID); !errors.As(err, &conflict) || conflict.Code != "pairing_redeemed" {
		t.Fatalf("revoke redeemed: %v", err)
	}
}

func caseSetDefaultLocalLabelKeepsAGivenName(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	label := func() string {
		t.Helper()
		m, err := s.GetMachine(ctx, db.LocalMachine)
		if err != nil {
			t.Fatal(err)
		}
		return m.Label
	}
	if got := label(); got != "" {
		t.Fatalf("fresh label %q, want unset", got)
	}
	if _, err := s.SetDefaultLocalLabel(ctx, " "); !isInvalid(err) {
		t.Fatalf("blank default: %v", err)
	}
	if set, err := s.SetDefaultLocalLabel(ctx, " workstation "); err != nil || !set || label() != "workstation" {
		t.Fatalf("first default: %v %v %q", set, err, label())
	}
	if set, err := s.SetDefaultLocalLabel(ctx, "other"); err != nil || set || label() != "workstation" {
		t.Fatalf("second default must not replace: %v %v %q", set, err, label())
	}
	if err := s.RenameMachine(ctx, db.LocalMachine, "studio"); err != nil {
		t.Fatal(err)
	}
	if set, err := s.SetDefaultLocalLabel(ctx, "workstation"); err != nil || set || label() != "studio" {
		t.Fatalf("rename must survive: %v %v %q", set, err, label())
	}
}

func wantMachineColor(t *testing.T, s *db.Store, ctx context.Context, id int64, color, override string) {
	t.Helper()
	m, err := s.GetMachineInfo(ctx, id)
	if err != nil || m.Color != color || m.ColorOverride != override {
		t.Fatalf("machine %d = %+v, %v, want color %q override %q", id, m, err, color, override)
	}
}

func caseMachineColors(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	key := newKey(t, s, ctx, db.EnrollmentKeyInput{}).Key
	first := mustKeyJoin(t, s, ctx, key, "worker", fpA).MachineID
	wantMachineColor(t, s, ctx, db.LocalMachine, "violet", "")
	wantMachineColor(t, s, ctx, first, "lime", "")
	for _, color := range []string{
		"violet", "copper", "berry", "denim", "coral", "amber",
		"lime", "fern", "mint", "lagoon", "sky", "orchid",
	} {
		if err := s.SetMachineColor(ctx, first, color); err != nil {
			t.Fatal(err)
		}
		wantMachineColor(t, s, ctx, first, color, color)
	}
	for _, color := range []string{"", "blue", "AUTO", " violet"} {
		if err := s.SetMachineColor(ctx, first, color); !isInvalid(err) {
			t.Fatalf("accepted %q: %v", color, err)
		}
	}
	if err := s.RenameMachine(ctx, first, "studio"); err != nil {
		t.Fatal(err)
	}
	mustKeyJoin(t, s, ctx, key, "renamed", fpA)
	wantMachineColor(t, s, ctx, first, "orchid", "orchid")

	// The override frees lime. Removal also frees orchid.
	second := pairMachine(t, s, ctx, "second").MachineID
	wantMachineColor(t, s, ctx, second, "lime", "")
	removeMachine(t, s, ctx, first)
	for _, id := range []int64{first, 999} {
		if err := s.SetMachineColor(ctx, id, "auto"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("set missing machine %d: %v", id, err)
		}
	}
	for _, color := range []string{"coral", "lagoon", "denim"} {
		id := pairMachine(t, s, ctx, color).MachineID
		wantMachineColor(t, s, ctx, id, color, "")
	}
	join(t, s, ctx, "restored", fpA)
	ms, err := s.ListMachines(ctx)
	if err != nil || len(ms) != 6 || ms[1].ID != first || ms[1].Color != "orchid" || ms[1].ColorOverride != "orchid" {
		t.Fatalf("machines after restore: %+v, %v", ms, err)
	}
	// A new assignment never takes a used color while one is free. Reset still gives
	// lime, which second holds.
	extra := pairMachine(t, s, ctx, "extra").MachineID
	wantMachineColor(t, s, ctx, extra, "fern", "")
	if err := s.SetMachineColor(ctx, first, "auto"); err != nil {
		t.Fatal(err)
	}
	wantMachineColor(t, s, ctx, first, "lime", "")
	wantMachineColor(t, s, ctx, second, "lime", "")
}

func caseTeamMachineColors(t *testing.T, open Factory) {
	f := newTeamsFixture(t, open)
	home := f.join(t, f.scope(f.team, f.alice), "home", fpA)
	away := f.join(t, f.scope(f.red, f.alice), "away", fpA)
	wantMachineColor(t, f.s, f.ctx, home.MachineID, "lime", "")
	wantMachineColor(t, f.s, f.ctx, away.MachineID, "violet", "")
	if err := f.s.SetMachineColor(f.ctx, home.MachineID, "berry"); err != nil {
		t.Fatal(err)
	}
	other := f.join(t, f.scope(f.red, f.bob), "other", fpB)
	wantMachineColor(t, f.s, f.ctx, other.MachineID, "lime", "")
	wantMachineColor(t, f.s, f.ctx, away.MachineID, "violet", "")
}

func caseMachineIcon(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := join(t, s, ctx, "box", fpA).MachineID
	want := func(when, icon, formFactor string) {
		t.Helper()
		m, err := s.GetMachineInfo(ctx, worker)
		if err != nil || db.MachineIcon(m) != icon || m.FormFactor != formFactor {
			t.Fatalf("%s: icon %q form factor %q, %v; want %q %q", when, db.MachineIcon(m), m.FormFactor, err, icon, formFactor)
		}
	}
	report := func(set func(context.Context, int64, string) (bool, error), value string, wantChanged bool) {
		t.Helper()
		if changed, err := set(ctx, worker, value); err != nil || changed != wantChanged {
			t.Fatalf("report %q: changed %v, %v", value, changed, err)
		}
	}
	choose := func(icon string) {
		t.Helper()
		if err := s.SetMachineIcon(ctx, worker, icon); err != nil {
			t.Fatal(err)
		}
	}
	want("nothing reported", "", "")
	report(s.SetMachineFormFactor, "laptop", true)
	report(s.SetMachineOS, db.OSLinux, true)
	want("a Linux without a distro", "laptop", "laptop")
	report(s.SetMachineDistro, "fedora", true)
	report(s.SetMachineDistro, "fedora", false)
	want("a distro without an icon", "laptop", "laptop")
	for _, distro := range []string{"arch", "debian", "ubuntu"} {
		report(s.SetMachineDistro, distro, true)
		want("detected "+distro, distro, "laptop")
	}
	report(s.SetMachineOS, db.OSMacOS, true)
	want("macOS, with a distro left from before", "macos", "laptop")
	report(s.SetMachineOS, db.OSOther, true)
	want("another OS", "laptop", "laptop")

	// The owner's choice wins over everything detected, meanwhile or later.
	report(s.SetMachineOS, db.OSLinux, true)
	choose("windows")
	want("an OS chosen", "windows", "laptop")
	choose("server")
	report(s.SetMachineDistro, "arch", true)
	want("a form factor chosen", "server", "server")
	for _, bad := range []string{"", "linux", "fedora", "AUTO", " arch"} {
		if err := s.SetMachineIcon(ctx, worker, bad); !isInvalid(err) {
			t.Fatalf("icon %q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", "Arch", "arch linux", strings.Repeat("a", 65)} {
		if _, err := s.SetMachineDistro(ctx, worker, bad); !isInvalid(err) {
			t.Fatalf("distro %q: %v", bad, err)
		}
	}
	removeMachine(t, s, ctx, worker)
	report(s.SetMachineDistro, "debian", false)
	for _, id := range []int64{worker, 999} {
		if err := s.SetMachineIcon(ctx, id, "auto"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("icon of missing machine %d: %v", id, err)
		}
	}
	join(t, s, ctx, "box", fpA)
	want("restored", "server", "server")
	choose("auto")
	want("auto again", "arch", "laptop")
}

func caseMachineFormFactor(t *testing.T, open Factory) {
	s, ctx := setup(t, open)
	worker := join(t, s, ctx, "box", fpA).MachineID
	want := func(formFactor, override string) {
		t.Helper()
		m, err := s.GetMachineInfo(ctx, worker)
		if err != nil || m.FormFactor != formFactor || db.MachineFormFactorOverride(m) != override {
			t.Fatalf("machine = %q override %q, %v; want %q override %q", m.FormFactor, db.MachineFormFactorOverride(m), err, formFactor, override)
		}
	}
	report := func(formFactor string, wantChanged bool) {
		t.Helper()
		if changed, err := s.SetMachineFormFactor(ctx, worker, formFactor); err != nil || changed != wantChanged {
			t.Fatalf("report %q: changed %v, %v", formFactor, changed, err)
		}
	}
	want("", "")
	report("laptop", true)
	report("laptop", false)
	want("laptop", "")
	// The owner's choice wins; what the machine reports meanwhile shows once
	// it is cleared.
	if err := s.SetMachineFormFactorOverride(ctx, worker, "server"); err != nil {
		t.Fatal(err)
	}
	report("desktop", true)
	want("server", "server")
	for _, bad := range []string{"", "tower", "AUTO", " laptop"} {
		if err := s.SetMachineFormFactorOverride(ctx, worker, bad); !isInvalid(err) {
			t.Fatalf("override %q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", "auto", "tower"} {
		if _, err := s.SetMachineFormFactor(ctx, worker, bad); !isInvalid(err) {
			t.Fatalf("report %q: %v", bad, err)
		}
	}
	removeMachine(t, s, ctx, worker)
	report("laptop", false)
	for _, id := range []int64{worker, 999} {
		if err := s.SetMachineFormFactorOverride(ctx, id, "auto"); !errors.Is(err, db.ErrNotFound) {
			t.Fatalf("override missing machine %d: %v", id, err)
		}
	}
	join(t, s, ctx, "box", fpA)
	want("server", "server")
	if err := s.SetMachineFormFactorOverride(ctx, worker, "auto"); err != nil {
		t.Fatal(err)
	}
	want("desktop", "")
}
