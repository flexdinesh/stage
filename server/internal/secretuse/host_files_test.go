package secretuse

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/testdir"
)

func TestHostVaultRejectsUnsafeCustody(t *testing.T) {
	data, keys := testdir.Short(t), testdir.Short(t)
	raw := fmt.Sprintf(`{"directory":%q,"keyVersion":1}`, keys)
	open := func() (func(), error) {
		s := &Service{provider: func(context.Context, db.HostRun) (HostTarget, bool) { return HostTarget{}, false }}
		return s.EnableVault(data, raw)
	}
	refuse := func() {
		t.Helper()
		if closeVault, err := open(); err != ErrUnavailable {
			if closeVault != nil {
				closeVault()
			}
			t.Fatal("accepted unsafe vault")
		}
	}
	write := func(name string, b []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(name, b, mode); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(name string) {
		t.Helper()
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	head, key := filepath.Join(keys, "head"), filepath.Join(keys, "key.1")
	k := make([]byte, 32)
	rand.Read(k)
	write(key, k, 0400)
	refuse() // never bootstrap on a missing head
	write(head, []byte("new\n"), 0600)
	closeVault, err := open()
	if err != nil {
		t.Fatal(err)
	}
	refuse() // a second server cannot operate on the same pointer
	closeVault()
	remove(key)
	write(key, k, 0644)
	refuse()
	remove(key)
	write(key, make([]byte, 32), 0400)
	refuse()
	remove(key)
	other := filepath.Join(keys, "other")
	write(other, k, 0400)
	if err := os.Symlink(other, key); err != nil {
		t.Fatal(err)
	}
	refuse()
	remove(key)
	write(key, k, 0400)
	write(filepath.Join(data, "vault", "orphan"), []byte{1}, 0600)
	refuse() // no reset over an existing catalog
}

func TestHostVaultScope(t *testing.T) {
	run := db.HostRun{SecretRun: db.SecretRun{Installation: "example", ProjectID: 3,
		Owner: db.AttemptIdentity{TeamID: 1, InitiatorUserID: 2}}, MachineID: db.LocalMachine, MachineOwner: 1, Generation: 1}
	target := HostTarget{ID: "example", Command: command()}
	scope := hostScope(run, target)
	if !scope.valid() {
		t.Fatal("invalid local scope")
	}
	for _, change := range []func(*db.HostRun){
		func(r *db.HostRun) { r.Owner.TeamID++ },
		func(r *db.HostRun) { r.Owner.InitiatorUserID++ },
		func(r *db.HostRun) { r.ProjectID++ },
		func(r *db.HostRun) { r.MachineID++ },
		func(r *db.HostRun) { r.MachineOwner++ },
		func(r *db.HostRun) { r.Generation++ },
		func(r *db.HostRun) { r.Personal = true },
		func(r *db.HostRun) { r.Registration = "other" },
		func(r *db.HostRun) { r.Installation = "other" },
	} {
		other := run
		change(&other)
		if hostScope(other, target) == scope {
			t.Fatal("catalog crossed scope")
		}
	}
	target.Command.Dir = "/other"
	if hostScope(run, target) == scope {
		t.Fatal("catalog followed a changed command")
	}
}
