package secretuse

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"slices"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/flexdinesh/stage/server/internal/principal"
)

// The proof and trusted host supply different registration and key sources.
type vaultScope struct {
	Installation, Registration string
	Team, Owner, Project       int64
	Machine                    principal.MachineID
	Enrollment                 uint64
}

func (s vaultScope) valid() bool {
	return s.Installation != "" && utf8.ValidString(s.Installation) &&
		s.Registration != "" && utf8.ValidString(s.Registration) &&
		s.Team > 0 && s.Owner > 0 && s.Project > 0 && s.Machine > 0 && s.Enrollment > 0
}

// The independent deployment authority pins the current snapshot outside
// backup storage. Only explicit enrollment may issue an empty initial head.
// Advance must durably compare and swap. An uncertain result locks the vault.
type vaultHead struct {
	KeyVersion uint64
	Revision   uuid.UUID
}

type vaultAuthority interface {
	current(vaultScope) (vaultHead, error)
	advance(vaultScope, vaultHead, vaultHead) error
}

// systemd LoadCredentialEncrypted handoff for a dedicated custodian.
// Only accept the supervisor's private credentials mount. No config file,
// environment value, interactive unlock or key generation on lookup.
type serviceCredentials struct{ mount fs.FS }

func (s vaultScope) credential(version uint64) string {
	scope, _ := json.Marshal(s)
	return fmt.Sprintf("stage-vault-%x-%d", sha256.Sum256(scope), version)
}

func (c serviceCredentials) aead(s vaultScope, version uint64) (cipher.AEAD, error) {
	if c.mount == nil || version == 0 {
		return nil, ErrUnavailable
	}
	f, err := c.mount.Open(s.credential(version))
	if err != nil {
		return nil, ErrUnavailable
	}
	defer f.Close()
	return readKey(f)
}

func readKey(f fs.File) (cipher.AEAD, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0400 || info.Size() != 32 {
		return nil, ErrUnavailable
	}
	var key [32]byte
	defer clear(key[:])
	if _, err := io.ReadFull(f, key[:]); err != nil || key == [32]byte{} {
		return nil, ErrUnavailable
	}
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, ErrUnavailable
	}
	return cipher.NewGCMWithRandomNonce(block)
}

type keySource interface {
	aead(vaultScope, uint64) (cipher.AEAD, error)
}

type vault struct {
	mu        sync.Mutex
	scope     vaultScope
	keys      keySource
	files     *os.Root
	authority vaultAuthority
}

// No unlock in place. Drop the instance and its reviews on lock, restart,
// enrollment change or provider failure. Never cache an unwrapped key.
func (v *vault) lock() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.keys = nil
}

type entry struct {
	ID      uuid.UUID
	Name    string
	Version int64
}

// A selection belongs to this exact unlocked instance. The owner review
// pins Name, ID and Version. A new review must reselect after restart.
type selection struct {
	entry
	source *vault
}

type record struct {
	Entry      entry
	Sealed     []byte
	LastUsedAt *time.Time `json:",omitempty"`
}

type catalog struct {
	head    vaultHead
	key     cipher.AEAD
	records []record
}

const maxEntries = 128

// Separate domains for the sealed index and the independently sealed
// values. Only the index binds the snapshot so unchanged values can stay
// sealed across unrelated edits. Fixed structs contain no arbitrary JSON.
func (s vaultScope) aad(head vaultHead, e entry) []byte {
	data, _ := json.Marshal(struct {
		Domain string
		Scope  vaultScope
		Head   vaultHead
		Entry  entry
	}{"stage/vault/v1", s, head, e})
	return data
}

func (s vaultScope) valueAAD(version uint64, e entry) []byte {
	return s.aad(vaultHead{KeyVersion: version}, e)
}

// Caller holds mu. Never infer a current key or revision from a backup.
func (v *vault) load() (*catalog, error) {
	c, err := v.readCatalog()
	if err != nil {
		v.keys = nil
	}
	return c, err
}

func (v *vault) readCatalog() (*catalog, error) {
	if !v.scope.valid() || v.authority == nil || v.files == nil || v.keys == nil {
		return nil, ErrUnavailable
	}
	head, err := v.authority.current(v.scope)
	if err != nil {
		return nil, ErrUnavailable
	}
	key, err := v.keys.aead(v.scope, head.KeyVersion)
	if err != nil {
		return nil, ErrUnavailable
	}
	c := &catalog{head: head, key: key}
	if head.Revision == uuid.Nil {
		return c, nil
	}
	file, err := v.files.Open(head.Revision.String())
	if err != nil {
		return nil, ErrUnavailable
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil || len(data) == 1<<20 {
		return nil, ErrUnavailable
	}
	index, err := key.Open(nil, nil, data, v.scope.aad(head, entry{}))
	if err != nil || json.Unmarshal(index, &c.records) != nil || len(c.records) > maxEntries {
		return nil, ErrUnavailable
	}
	return c, nil
}

// Write and sync immutable ciphertext before publishing its random revision.
// On ambiguity retain both files. Only the protected head selects a winner.
func (v *vault) commit(c *catalog, version uint64) error {
	next := vaultHead{KeyVersion: version, Revision: uuid.New()}
	index, err := json.Marshal(c.records)
	if err != nil {
		return ErrUnavailable
	}
	data := c.key.Seal(nil, nil, index, v.scope.aad(next, entry{}))
	f, err := v.files.OpenFile(next.Revision.String(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return ErrUnavailable
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return ErrUnavailable
	}
	dir, err := v.files.Open(".")
	if err != nil {
		return ErrUnavailable
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return ErrUnavailable
	}
	if v.authority.advance(v.scope, c.head, next) != nil {
		v.keys = nil
		return ErrUnavailable
	}
	if c.head.Revision != uuid.Nil {
		_ = v.files.Remove(c.head.Revision.String())
	}
	return nil
}

func (v *vault) list() ([]selection, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.load()
	if err != nil {
		return nil, err
	}
	out := make([]selection, len(c.records))
	for i, r := range c.records {
		out[i] = selection{r.Entry, v}
	}
	return out, nil
}

func (v *vault) find(c *catalog, selected selection) int {
	if selected.source != v {
		return -1
	}
	return slices.IndexFunc(c.records, func(r record) bool { return r.Entry == selected.entry })
}

func (v *vault) create(name string, value []byte) (selection, error) {
	defer clear(value)
	v.mu.Lock()
	defer v.mu.Unlock()
	if !identifier.MatchString(name) || !validInput(value) {
		return selection{}, ErrInvalid
	}
	c, err := v.load()
	if err != nil {
		return selection{}, err
	}
	if len(c.records) >= maxEntries || slices.ContainsFunc(c.records, func(r record) bool { return r.Entry.Name == name }) {
		return selection{}, ErrConflict
	}
	e := entry{uuid.New(), name, 1}
	c.records = append(c.records, record{Entry: e, Sealed: c.key.Seal(nil, nil, value, v.scope.valueAAD(c.head.KeyVersion, e))})
	if err := v.commit(c, c.head.KeyVersion); err != nil {
		return selection{}, err
	}
	return selection{e, v}, nil
}

func (v *vault) replace(selected selection, value []byte) (selection, error) {
	defer clear(value)
	v.mu.Lock()
	defer v.mu.Unlock()
	if !validInput(value) {
		return selection{}, ErrInvalid
	}
	c, err := v.load()
	if err != nil {
		return selection{}, err
	}
	i := v.find(c, selected)
	if i < 0 || selected.Version == math.MaxInt64 {
		return selection{}, ErrConflict
	}
	e := selected.entry
	e.Version++
	c.records[i] = record{Entry: e, Sealed: c.key.Seal(nil, nil, value, v.scope.valueAAD(c.head.KeyVersion, e))}
	if err := v.commit(c, c.head.KeyVersion); err != nil {
		return selection{}, err
	}
	return selection{e, v}, nil
}

func (v *vault) remove(selected selection) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.load()
	if err != nil {
		return err
	}
	i := v.find(c, selected)
	if i < 0 {
		return ErrConflict
	}
	c.records = slices.Delete(c.records, i, i+1)
	return v.commit(c, c.head.KeyVersion)
}

// A new, independently provisioned key must be available alongside the
// current one. Publish all bumped versions together, or none of them.
func (v *vault) rotate(version uint64) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.load()
	if err != nil {
		return err
	}
	if version <= c.head.KeyVersion {
		return ErrConflict
	}
	next, err := v.keys.aead(v.scope, version)
	if err != nil {
		return ErrUnavailable
	}
	for i := range c.records {
		r := &c.records[i]
		if r.Entry.Version == math.MaxInt64 {
			return ErrConflict
		}
		value, err := c.key.Open(nil, nil, r.Sealed, v.scope.valueAAD(c.head.KeyVersion, r.Entry))
		if err != nil {
			return ErrUnavailable
		}
		r.Entry.Version++
		r.Sealed = next.Seal(nil, nil, value, v.scope.valueAAD(version, r.Entry))
		clear(value)
	}
	c.key = next
	return v.commit(c, version)
}

// Pin before owner verification. Supersede the ad hoc decision and never
// resolve the name a second time, even after replacement or rotation.
func (o Owner) selectSaved(decision string, selected selection) (string, error) {
	b := o.run
	if b == nil || selected.source == nil {
		return "", ErrUnavailable
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.expire()
	r := b.active
	if r == nil || r.State != Pending || r.command == nil || r.key != selected.Name ||
		r.decision != decision || decision == "" || r.saved.source != nil {
		return "", ErrUnavailable
	}
	r.saved = selected
	r.decision = uuid.NewString()
	return r.decision, nil
}

// use accepts only a pending direct command. Never return a value or
// reserve it for a later proposal. Release both locks before adapter I/O.
func (v *vault) use(o Owner, decision string, machine principal.MachineID) (Receipt, error) {
	b := o.run
	if b == nil {
		return Receipt{}, ErrUnavailable
	}
	v.mu.Lock()
	c, err := v.load()
	if err != nil {
		v.mu.Unlock()
		return Receipt{}, err
	}
	b.mu.Lock()
	r, err := v.spendLocked(c, b, decision, machine)
	v.mu.Unlock()
	if err != nil {
		b.mu.Unlock()
		return Receipt{}, err
	}
	return b.executeLocked(r), nil
}

func (v *vault) spendLocked(c *catalog, b *binding, decision string, machine principal.MachineID) (*request, error) {
	b.expire()
	r, s := b.active, b.scope
	if r == nil || r.State != Pending || r.command == nil ||
		r.decision != decision || decision == "" || v.scope.Installation != s.Installation ||
		v.scope.Registration != s.Registration || v.scope.Project != s.ProjectID || v.scope.Machine != machine ||
		v.scope.Team != s.Owner.TeamID || v.scope.Owner != s.Owner.InitiatorUserID {
		return nil, ErrUnavailable
	}
	i := v.find(c, r.saved)
	if i < 0 {
		return nil, ErrUnavailable
	}
	value, err := c.key.Open(nil, nil, c.records[i].Sealed, v.scope.valueAAD(c.head.KeyVersion, r.saved.entry))
	if err != nil {
		return nil, ErrUnavailable
	}
	defer clear(value)
	return b.decideLocked(decision, true, value)
}
