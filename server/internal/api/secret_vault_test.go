package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/testdir"
)

func testVaultKeys(t *testing.T) (string, []byte) {
	t.Helper()
	keys := testdir.Short(t)
	key := make([]byte, 32)
	rand.Read(key)
	if err := os.WriteFile(filepath.Join(keys, "key.1"), key, 0400); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keys, "head"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return keys, key
}

// Real browser and agent principals, temporary operator keys, filesystem,
// receipt store and server. No assertion ever prints private input.
func TestSecretOwnerVault(t *testing.T) {
	le := newLiveEnv(t)
	id, thread := le.run(t, le.alice, le.bob, "")
	f := &secretFixture{t: t, canary: rand.Text(), owner: le.bob, other: le.alice, agent: le.bobAgent,
		caller: fmt.Sprintf("%d:%s", dbtest.T3Connection, thread), path: fmt.Sprintf("/api/tasks/%d/attempts/1/secret-requests", id)}
	data := testdir.Short(t)
	keys, key := testVaultKeys(t)
	write := func(path string, b []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, b, mode); err != nil {
			t.Fatal(err)
		}
	}
	start := func(version int) func() {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		d := *le.deps
		var err error
		d.Secrets, err = secretuse.NewService(ctx, le.store, le.auth.StartAccess, f.provider, d.Engine.Connections.ProposalSession)
		if err != nil {
			t.Fatal(err)
		}
		closeVault, err := d.Secrets.EnableVault(data, fmt.Sprintf(`{"directory":%q,"keyVersion":%d}`, keys, version))
		if err != nil {
			t.Fatal(err)
		}
		f.serve(d)
		stop := sync.OnceFunc(func() { f.server.Close(); cancel(); closeVault() })
		t.Cleanup(stop)
		return stop
	}
	list := func(body string) secretuse.VaultList {
		t.Helper()
		var out secretuse.VaultList
		if json.Unmarshal([]byte(f.expect("owner", "/vault", body, 200)), &out) != nil || out.Target != "local" || out.Revision == "" || out.Entries == nil {
			t.Fatal("missing owner metadata")
		}
		return out
	}
	request := func(direct bool) secretuse.HostReview {
		t.Helper()
		f.receipt(f.expect("agent", "", f.request(direct), 200), "pending_input")
		r := f.review()
		if r.Worker || r.VaultEnabled != direct {
			t.Fatal("incorrect local approval options")
		}
		return r
	}
	approve := func(r secretuse.HostReview, extra string, want int) string {
		t.Helper()
		body := strings.TrimSuffix(decisionJSON(r, true, ""), "}") + "," + extra + "}"
		return f.expect("owner", "/"+r.Ref.String()+"/decision", body, want)
	}
	encode := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	snapshot := func() (string, []byte) {
		t.Helper()
		files, err := os.ReadDir(filepath.Join(data, "vault"))
		if err != nil || len(files) != 1 {
			t.Fatal("expected one current snapshot")
		}
		path := filepath.Join(data, "vault", files[0].Name())
		b, err := os.ReadFile(path)
		if err != nil || len(b) == 0 || bytes.Contains(b, []byte(f.canary)) || bytes.Contains(b, []byte("sample")) || bytes.Contains(b, key) {
			t.Fatal("unsafe snapshot")
		}
		return path, b
	}
	stop := start(1)
	f.expect("agent", "/vault", "", 403)
	f.expect("agent", "/vault", "{}", 403)
	f.expect("other", "/vault", "", 404)
	f.expect("other", "/vault", "{}", 404)
	empty := list("")
	if empty.TaskID != id || empty.Attempt != 1 || empty.ProjectID <= 0 || empty.MachineID != db.LocalMachine || empty.TeamID <= 0 || empty.AccountID <= 0 || len(empty.LastUsedAt) != 0 {
		t.Fatal("incorrect owner scope")
	}
	r := request(false)
	save := fmt.Sprintf(`"value":%q,"save":%q`, f.canary, empty.Revision)
	approve(r, save, 400)
	f.expect("owner", "/"+r.Ref.String()+"/decision", decisionJSON(r, false, ""), 200)
	r = request(true)
	f.receipt(approve(r, save, 200), "succeeded")
	approve(r, save, 409)
	first := list("")
	if len(first.Entries) != 1 || first.Entries[0].Name != "sample" || first.Entries[0].Version != 1 || first.Revision == empty.Revision {
		t.Fatal("save did not bind name and version")
	}
	_, initial := snapshot()
	old := first.Entries[0]
	if first.LastUsedAt[old.ID].IsZero() {
		t.Fatal("missing saved use")
	}
	selected := `"saved":` + encode(old)
	// A reinstalled adapter may open the catalog for new work, but cannot
	// release the value on a decision from the previous installation.
	r = request(true)
	local, ok := le.engine.Connections.Machines().Local(db.LocalMachine)
	if !ok {
		t.Fatal("missing local machine")
	}
	adapter, ok := local.Adapter(dbtest.T3Connection)
	if !ok {
		t.Fatal("missing adapter")
	}
	local.Retired(dbtest.T3Connection)
	f.expect("owner", "/vault", "", 409)
	local.Install(dbtest.T3Connection, dbtest.T3Connection, adapter)
	approve(r, selected, 409)
	r = request(true)
	approve(r, selected+`,"value":"other"`, 400)
	approve(r, fmt.Sprintf(`"value":%q,"save":%q`, f.canary, first.Revision), 409)
	if f.calls.Load() != 1 {
		t.Fatal("duplicate save dispatched")
	}
	replace := fmt.Sprintf(`{"action":"replace","revision":%q,"entry":%s,"value":%q}`, first.Revision, encode(old), f.canary)
	second := list(replace)
	f.expect("owner", "/vault", replace, 409)
	approve(r, selected, 409)
	if len(second.LastUsedAt) != 0 || second.Entries[0].Version != 2 || second.Entries[0].ID != old.ID || f.calls.Load() != 1 {
		t.Fatal("stale approval reached consumer")
	}
	f.expect("owner", "/"+r.Ref.String()+"/decision", decisionJSON(r, false, ""), 200)
	path, current := snapshot()
	stop()

	// Old backups, bit flips and a different operator pin cannot select data.
	write(path, initial, 0600)
	stop = start(1)
	f.expect("owner", "/vault", "", 409)
	write(path, current, 0600)
	f.expect("owner", "/vault", "", 409)
	stop()
	corrupt := bytes.Clone(current)
	corrupt[0] ^= 1
	write(path, corrupt, 0600)
	stop = start(1)
	f.expect("owner", "/vault", "", 409)
	stop()
	write(path, current, 0600)
	f.changed.Store(true)
	stop = start(1)
	f.expect("owner", "/vault", "", 409)
	stop()
	f.changed.Store(false)
	stop = start(1)
	restored := list("")
	if restored.Entries[0] != second.Entries[0] || restored.Revision == second.Revision {
		t.Fatal("restore lost version or accepted stale management revision")
	}
	stop()

	rand.Read(key)
	write(filepath.Join(keys, "key.2"), key, 0400)
	stop = start(2)
	rotated := list("")
	if rotated.Entries[0].Version != 3 || rotated.Entries[0].ID != old.ID {
		t.Fatal("rotation did not invalidate selections")
	}
	stop()
	if err := os.Remove(filepath.Join(keys, "key.1")); err != nil {
		t.Fatal(err)
	}
	stop = start(2)
	defer stop()
	rotated = list("")
	r = request(true)
	approve(r, `"saved":`+encode(restored.Entries[0]), 409)
	body := strings.TrimSuffix(decisionJSON(r, true, ""), "}") + `,"saved":` + encode(rotated.Entries[0]) + "}"
	results := make(chan int, 4)
	for range cap(results) {
		go func() { code, _ := f.send("owner", "/"+r.Ref.String()+"/decision", body); results <- code }()
	}
	wins := 0
	for range cap(results) {
		switch <-results {
		case 200:
			wins++
		case 409:
		default:
			t.Error("unexpected decision response")
		}
	}
	if wins != 1 || f.calls.Load() != 2 {
		t.Fatal("concurrent decisions dispatched more than once")
	}
	f.receipt(f.expect("agent", "/"+r.Ref.String(), "", 200), "succeeded")
	r = request(true)
	used := list("")
	if used.LastUsedAt[old.ID].IsZero() || used.Revision == rotated.Revision || used.Entries[0] != rotated.Entries[0] {
		t.Fatal("use must update the catalog without replacing the selected identity")
	}
	removed := list(fmt.Sprintf(`{"action":"delete","revision":%q,"entry":%s}`, used.Revision, encode(rotated.Entries[0])))
	created := list(fmt.Sprintf(`{"action":"create","revision":%q,"name":"sample","value":%q}`, removed.Revision, f.canary))
	if len(removed.Entries) != 0 || created.Entries[0].ID == old.ID {
		t.Fatal("deleted identity reused")
	}
	approve(r, `"saved":`+encode(rotated.Entries[0]), 409)
	if err := os.Remove(filepath.Join(keys, "key.2")); err != nil {
		t.Fatal(err)
	}
	approve(r, `"saved":`+encode(created.Entries[0]), 409)
	if !strings.Contains(f.expect("owner", "/vault", "", 409), "secret_vault_locked") {
		t.Fatal("key loss did not lock the vault")
	}
	if f.calls.Load() != 2 {
		t.Fatal("dispatch after revocation")
	}
}
