package secretuse

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"os"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
)

// Only the test authority can enroll a scope. Simulate an independent
// current revision that survives a custodian restart and backup restore.
type testAuthority struct {
	scope           vaultScope
	head            vaultHead
	lost, uncertain bool
}

func (a *testAuthority) current(scope vaultScope) (vaultHead, error) {
	if scope != a.scope || a.lost {
		return vaultHead{}, ErrUnavailable
	}
	return a.head, nil
}

func (a *testAuthority) advance(scope vaultScope, from, to vaultHead) error {
	if scope != a.scope || a.lost || from != a.head {
		return ErrConflict
	}
	a.head = to
	if a.uncertain {
		return ErrUnavailable
	}
	return nil
}

type vaultFixture struct {
	*testAuthority
	files *os.Root
	mount fstest.MapFS
}

func newFixture(t *testing.T) *vaultFixture {
	t.Helper()
	files, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	s := scope()
	vs := vaultScope{Installation: s.Installation, Registration: s.Registration, Owner: s.Owner.InitiatorUserID, Team: s.Owner.TeamID, Project: s.ProjectID, Machine: 5, Enrollment: 1}
	f := &vaultFixture{&testAuthority{scope: vs, head: vaultHead{KeyVersion: 1}}, files, fstest.MapFS{}}
	for _, version := range []uint64{1, 2} {
		key := make([]byte, 32)
		rand.Read(key)
		f.mount[vs.credential(version)] = &fstest.MapFile{Data: key, Mode: 0400}
	}
	return f
}

func (f *vaultFixture) open() *vault {
	return &vault{scope: f.scope, keys: serviceCredentials{f.mount}, files: f.files, authority: f.testAuthority}
}

func (f *vaultFixture) snapshot(t *testing.T) []byte {
	t.Helper()
	b, err := f.files.ReadFile(f.head.Revision.String())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *vaultFixture) restore(t *testing.T, b []byte) {
	t.Helper()
	if err := f.files.WriteFile(f.head.Revision.String(), b, 0600); err != nil {
		t.Fatal(err)
	}
}

func save(t *testing.T, v *vault, name, input string) selection {
	t.Helper()
	value := []byte(input)
	e, err := v.create(name, value)
	if err != nil || e.Version != 1 || e.ID == uuid.Nil || !bytes.Equal(value, make([]byte, len(value))) {
		t.Fatal("save failed or retained input", err)
	}
	return e
}

func pendingUse(t *testing.T, selected selection, run consumer) (Owner, string) {
	t.Helper()
	a, o := bind(t, t.Context(), run)
	cmd := command()
	if _, err := a.Request("id", selected.Name, "test", &cmd); err != nil {
		t.Fatal(err)
	}
	decision, err := o.selectSaved(review(t, o).Decision, selected)
	if err != nil {
		t.Fatal(err)
	}
	return o, decision
}

func TestSavedUseAndInvalidation(t *testing.T) {
	f := newFixture(t)
	v := f.open()
	first := save(t, v, "example", rand.Text())
	if _, err := v.create(first.Name, []byte("other")); err != ErrConflict {
		t.Fatal("duplicate name")
	}
	o, decision := pendingUse(t, first, unexpected)
	value := rand.Text()
	next, err := v.replace(first, []byte(value))
	if err != nil || next.Version != 2 || next.ID != first.ID {
		t.Fatal("replacement lost identity", err)
	}
	if _, err := v.use(o, decision, 5); err != ErrUnavailable {
		t.Fatal("reused replaced version")
	}
	if _, err := o.selectSaved(decision, next); err != ErrUnavailable {
		t.Fatal("changed selection after review")
	}
	if _, err := o.Decide(decision, true, []byte(value)); err != ErrConflict {
		t.Fatal("substituted ad hoc input")
	}
	if _, err := v.replace(first, []byte("other")); err != ErrConflict || v.remove(first) != ErrConflict {
		t.Fatal("stale edit")
	}
	if err := v.rotate(2); err != nil {
		t.Fatal(err)
	}
	if v.rotate(1) != ErrConflict || v.remove(next) != ErrConflict {
		t.Fatal("key or entry rollback")
	}
	delete(f.mount, f.scope.credential(1))
	list, err := v.list()
	if err != nil || len(list) != 1 || list[0].Version != 3 || list[0].ID != first.ID {
		t.Fatal("rotation lost entry")
	}
	v.lock()
	if _, err := v.list(); err != ErrUnavailable {
		t.Fatal("locked vault listed metadata")
	}
	v = f.open()
	if v.remove(list[0]) != ErrConflict {
		t.Fatal("selection survived restart")
	}
	list, err = v.list()
	if err != nil || len(list) != 1 {
		t.Fatal("restart lost current entry")
	}
	current := list[0]
	o, decision = pendingUse(t, current, func(_ context.Context, _ Command, r io.Reader) State {
		got, err := io.ReadAll(r)
		if err != nil || string(got) != value+"\n" {
			t.Error("wrong rotated input")
		}
		return Succeeded
	})
	if _, err := v.use(o, decision, 6); err != ErrUnavailable {
		t.Fatal("wrong machine")
	}
	if _, err := v.use(o, "other", 5); err != ErrUnavailable {
		t.Fatal("wrong decision")
	}
	var wg sync.WaitGroup
	results := make(chan Receipt, 8)
	for range cap(results) {
		wg.Go(func() {
			if receipt, err := v.use(o, decision, 5); err == nil {
				results <- receipt
			}
		})
	}
	wg.Wait()
	if len(results) != 1 || (<-results).State != Succeeded {
		t.Fatal("expected one successful dispatch")
	}
	if err := v.remove(current); err != nil {
		t.Fatal(err)
	}
	recreated := save(t, v, current.Name, value)
	if recreated.ID == current.ID || v.remove(current) != ErrConflict {
		t.Fatal("resurrected selection")
	}
}

func TestSavedRestore(t *testing.T) {
	f := newFixture(t)
	v := f.open()
	value := rand.Text()
	e := save(t, v, "example", value)
	old := f.snapshot(t)
	if bytes.Contains(old, []byte(value)) || bytes.Contains(old, []byte(e.Name)) {
		t.Fatal("unsealed backup")
	}
	e, err := v.replace(e, []byte(value))
	if err != nil {
		t.Fatal(err)
	}
	current := f.snapshot(t)
	damaged := slices.Clone(current)
	damaged[len(damaged)/2] ^= 1
	for _, data := range [][]byte{damaged, old, nil} {
		f.restore(t, data)
		if _, err := f.open().list(); err != ErrUnavailable {
			t.Fatal("accepted tampered or stale backup")
		}
	}
	f.restore(t, current)
	v = f.open()
	list, err := v.list()
	if err != nil || len(list) != 1 || list[0].entry != e.entry {
		t.Fatal("current restore failed")
	}
	if err := v.remove(list[0]); err != nil {
		t.Fatal(err)
	}
	f.restore(t, current)
	if _, err := f.open().list(); err != ErrUnavailable {
		t.Fatal("restored deleted record")
	}
}

func TestSavedRecordAuthentication(t *testing.T) {
	f := newFixture(t)
	v := f.open()
	first := save(t, v, "first", "example")
	save(t, v, "second", "example")
	c, err := v.load()
	if err != nil {
		t.Fatal(err)
	}
	// Even an authenticated index with misassociated value bytes cannot
	// cause a different entry to be used, or launder it through rotation.
	a, b := c.records[0], c.records[1]
	if bytes.Equal(a.Sealed[:12], b.Sealed[:12]) {
		t.Fatal("nonce reuse")
	}
	for _, change := range []func(*record){
		func(r *record) { r.Entry.Name = "changed" },
		func(r *record) { r.Entry.ID = uuid.New() },
		func(r *record) { r.Entry.Version++ },
		func(r *record) { r.Sealed = b.Sealed },
		func(r *record) { r.Sealed = slices.Clone(r.Sealed); r.Sealed[0] ^= 1 },
	} {
		r := a
		change(&r)
		c.records[0] = r
		index, err := json.Marshal(c.records)
		if err != nil {
			t.Fatal(err)
		}
		f.restore(t, c.key.Seal(nil, nil, index, v.scope.aad(c.head, entry{})))
		o, d := pendingUse(t, selection{r.Entry, v}, unexpected)
		if _, err := v.use(o, d, 5); err != ErrUnavailable {
			t.Fatal("accepted substituted value")
		}
		if v.rotate(2) != ErrUnavailable {
			t.Fatal("rotated substituted value")
		}
	}
	if first.entry != a.Entry {
		t.Fatal("unexpected order")
	}
}

func TestSavedScope(t *testing.T) {
	f := newFixture(t)
	v := f.open()
	e := save(t, v, "example", "example")
	for _, change := range []func(*vaultScope){
		func(s *vaultScope) { s.Installation += "2" },
		func(s *vaultScope) { s.Registration += "2" },
		func(s *vaultScope) { s.Team++ },
		func(s *vaultScope) { s.Owner++ },
		func(s *vaultScope) { s.Project++ },
		func(s *vaultScope) { s.Machine++ },
		func(s *vaultScope) { s.Enrollment++ },
	} {
		s := f.scope
		change(&s)
		// Even with identical key bytes and revision in a different scope.
		copy := f.open()
		copy.scope = s
		copy.authority = &testAuthority{scope: s, head: f.head}
		f.mount[s.credential(1)] = f.mount[f.scope.credential(1)]
		if _, err := copy.list(); err != ErrUnavailable {
			t.Fatal("accepted foreign scope")
		}
	}
	a, o := bind(t, t.Context(), unexpected)
	cmd := command()
	if _, err := a.Request("id", "other", "test", &cmd); err != nil {
		t.Fatal(err)
	}
	if _, err := o.selectSaved(review(t, o).Decision, e); err != ErrUnavailable {
		t.Fatal("substituted name")
	}
	a, o = bind(t, t.Context(), unexpected)
	if _, err := a.Request("id", e.Name, "test", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := o.selectSaved(review(t, o).Decision, e); err != ErrUnavailable {
		t.Fatal("reserved saved input")
	}
}

func TestSavedUnavailable(t *testing.T) {
	f := newFixture(t)
	v := f.open()
	e := save(t, v, "example", "example")
	name := f.scope.credential(1)
	key := f.mount[name]
	delete(f.mount, name)
	o, d := pendingUse(t, e, unexpected)
	if _, err := v.use(o, d, 5); err != ErrUnavailable {
		t.Fatal("cached lost key")
	}
	for _, length := range []int{16, 32, 33} {
		f.mount[name] = &fstest.MapFile{Data: bytes.Repeat([]byte{1}, length), Mode: 0400}
		if _, err := f.open().list(); err != ErrUnavailable {
			t.Fatal("wrong key")
		}
	}
	f.mount[name] = &fstest.MapFile{Data: key.Data, Mode: 0444}
	if _, err := f.open().list(); err != ErrUnavailable {
		t.Fatal("accepted exposed credential")
	}
	f.mount[name] = key
	if _, err := v.list(); err != ErrUnavailable {
		t.Fatal("auto unlock after failure")
	}
	f.lost = true
	if _, err := f.open().create("other", []byte("example")); err != ErrUnavailable {
		t.Fatal("reset lost authority")
	}
	f.lost = false
	f.uncertain = true
	v = f.open()
	if v.rotate(2) != ErrUnavailable {
		t.Fatal("uncertain commit succeeded")
	}
	if _, err := v.list(); err != ErrUnavailable {
		t.Fatal("uncertain writer remained unlocked")
	}
	list, err := f.open().list()
	if err != nil || len(list) != 1 || list[0].Version != 2 {
		t.Fatal("lost committed rotation on restart")
	}
}
