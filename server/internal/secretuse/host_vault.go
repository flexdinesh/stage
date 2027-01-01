package secretuse

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/google/uuid"
)

var ErrVaultLocked = errors.New("vault locked")

// Owner metadata only. No exported operation returns plaintext.
type SavedEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version int64  `json:"version"`
}

type VaultList struct {
	TaskID     int64                `json:"taskId"`
	Attempt    int                  `json:"attempt"`
	ProjectID  int64                `json:"projectId"`
	TeamID     int64                `json:"teamId"`
	AccountID  int64                `json:"accountId"`
	MachineID  int64                `json:"machineId"`
	LastUsedAt map[string]time.Time `json:"lastUsedAt"`
	Revision   string               `json:"revision"`
	Target     string               `json:"target"`
	Entries    []SavedEntry         `json:"entries"`
}

type VaultChange struct {
	Revision string      `json:"revision"`
	Action   string      `json:"action"`
	Name     *string     `json:"name"`
	Entry    *SavedEntry `json:"entry"`
	Value    *string     `json:"value"`
}

func digest(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Local registrations may have no device key. Bind their creation time,
// owner, access mode, membership generation and exact operator pin too.
func hostScope(run db.HostRun, t HostTarget) vaultScope {
	return vaultScope{
		Installation: run.Installation, Team: run.Owner.TeamID, Owner: run.Owner.InitiatorUserID,
		Project: run.ProjectID, Machine: principal.MachineID(run.MachineID), Enrollment: 1,
		Registration: digest([]any{"stage/host-vault/v1", run.Registration, run.Registered.UTC(), run.MachineOwner,
			run.Personal, run.Generation, t.ID, t.Command}),
	}
}

// Caller holds h.mu. Never switch an opened catalog to a different scope.
// Rotation happens under exclusive ownership before issuing metadata.
func (h *hostVault) authorized(ctx context.Context, a Session, review *hostEntry, live func(context.Context) bool) (*vault, string, error) {
	if a.run.MachineID != db.LocalMachine || !a.owner || live == nil || !live(ctx) {
		return nil, "", ErrUnavailable
	}
	fresh, err := a.s.Open(ctx, a.run.TaskID, a.run.Attempt, nil)
	if err != nil || fresh.run != a.run {
		return nil, "", ErrUnavailable
	}
	var t HostTarget
	if review != nil {
		var ok bool
		t, ok = review.current(ctx, a)
		if !ok {
			return nil, "", ErrUnavailable
		}
	} else {
		current, code := a.target(ctx)
		if code != "" {
			return nil, "", ErrUnavailable
		}
		t = current.HostTarget
	}
	scope := hostScope(a.run, t)
	if h.store == nil {
		h.store = &vault{scope: scope, keys: h, files: h.files, authority: h}
		if h.head.KeyVersion < h.version {
			if err := h.store.rotate(h.version); err != nil {
				h.store.lock()
				return nil, "", ErrUnavailable
			}
		}
	}
	if h.store.scope != scope {
		return nil, "", ErrUnavailable
	}
	return h.store, t.ID, nil
}

func (h *hostVault) revision(run db.HostRun) string {
	return digest([]any{h.instance, h.head, run})
}

func (e entry) metadata() SavedEntry { return SavedEntry{e.ID.String(), e.Name, e.Version} }

func selectEntry(v *vault, pin SavedEntry) (selection, error) {
	id, err := uuid.Parse(pin.ID)
	if err != nil || id == uuid.Nil || id.String() != pin.ID || pin.Version <= 0 || !identifier.MatchString(pin.Name) {
		return selection{}, ErrInvalid
	}
	return selection{entry{id, pin.Name, pin.Version}, v}, nil
}

func (a Session) LocalConsumer() bool { return a.run.MachineID == db.LocalMachine }

func (a Session) Vault(ctx context.Context, change *VaultChange, live func(context.Context) bool) (VaultList, error) {
	h := a.s.saved
	if h == nil || !a.owner {
		return VaultList{}, ErrUnavailable
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	v, target, err := h.authorized(ctx, a, nil, live)
	if err != nil {
		return VaultList{}, err
	}
	if change != nil {
		if change.Revision != h.revision(a.run) {
			return VaultList{}, ErrConflict
		}
		if err := v.change(*change); err != nil {
			return VaultList{}, err
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	c, err := v.load()
	if err != nil {
		return VaultList{}, ErrVaultLocked
	}
	r := a.run
	out := VaultList{
		TaskID: r.TaskID, Attempt: r.Attempt, ProjectID: r.ProjectID, MachineID: r.MachineID,
		TeamID: r.Owner.TeamID, AccountID: r.Owner.InitiatorUserID,
		Revision: h.revision(r), Target: target, Entries: make([]SavedEntry, len(c.records)),
		LastUsedAt: make(map[string]time.Time),
	}
	for i, item := range c.records {
		out.Entries[i] = item.Entry.metadata()
		if item.LastUsedAt != nil {
			out.LastUsedAt[out.Entries[i].ID] = *item.LastUsedAt
		}
	}
	return out, nil
}

func (v *vault) change(c VaultChange) error {
	switch {
	case c.Action == "create" && c.Name != nil && c.Entry == nil && c.Value != nil:
		_, err := v.create(*c.Name, []byte(*c.Value))
		return err
	case c.Action == "replace" && c.Name == nil && c.Entry != nil && c.Value != nil,
		c.Action == "delete" && c.Name == nil && c.Entry != nil && c.Value == nil:
		sel, err := selectEntry(v, *c.Entry)
		if err != nil {
			return err
		}
		if c.Action == "delete" {
			return v.remove(sel)
		}
		_, err = v.replace(sel, []byte(*c.Value))
		return err
	}
	return ErrInvalid
}

type DecisionInput struct {
	Value []byte
	Save  *string
	Saved *SavedEntry
}

// Lock order: attempt, host vault, catalog. A save is create-only. Refuse
// an expired receipt before writing. A durable save grants no execution.
func (a Session) prepareSaved(ctx context.Context, e *hostEntry, in DecisionInput, live func(context.Context) bool) (selection, error) {
	h := a.s.saved
	if h == nil {
		return selection{}, ErrUnavailable
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	v, _, err := h.authorized(ctx, a, e, live)
	if err != nil {
		return selection{}, ErrUnavailable
	}
	if in.Save != nil {
		if *in.Save != h.revision(a.run) {
			return selection{}, ErrConflict
		}
		row, err := a.receipts.Status(ctx, e.row.Ref)
		if err != nil || row.Decision != e.row.Decision || row.Revision != e.row.Revision {
			return selection{}, ErrConflict
		}
		return v.create(e.request.Key, in.Value)
	}
	sel, err := selectEntry(v, *in.Saved)
	if err != nil {
		return selection{}, err
	}
	list, err := v.list()
	if err != nil {
		return selection{}, err
	}
	if sel.Name != e.request.Key || !slices.Contains(list, sel) {
		return selection{}, ErrConflict
	}
	return sel, nil
}

// The receiver permit orders use against replacement and deletion. Read
// the exact record under the same lock. Never retain it for deferred use.
func (a Session) receive(ctx context.Context, e hostEntry, selected selection, line []byte, live func(context.Context) bool) ([]byte, bool) {
	var used *catalog
	var index int
	if v := selected.source; v != nil {
		h := a.s.saved
		h.mu.Lock()
		defer h.mu.Unlock()
		current, _, err := h.authorized(ctx, a, &e, live)
		if err != nil || current != v {
			return nil, false
		}
		v.mu.Lock()
		defer v.mu.Unlock()
		c, err := v.load()
		if err != nil {
			return nil, false
		}
		i := v.find(c, selected)
		if i < 0 {
			return nil, false
		}
		value, err := c.key.Open(nil, nil, c.records[i].Sealed, v.scope.valueAAD(c.head.KeyVersion, selected.entry))
		defer clear(value)
		if err != nil || !validInput(value) {
			return nil, false
		}
		line = make([]byte, len(value)+1)
		copy(line, value)
		line[len(value)] = '\n'
		used, index = c, i
	}
	row := e.row
	ok, err := a.receipts.Receive(ctx, row.Ref, row.Revision, row.ExecutionID)
	if err != nil || !ok {
		clear(line)
		return nil, false
	}
	// Record the spent permit under the same locks as revocation. A use
	// is not evidence of command success. Never release on a failed write.
	if used != nil {
		now := time.Now().UTC()
		used.records[index].LastUsedAt = &now
		if selected.source.commit(used, used.head.KeyVersion) != nil || !live(ctx) {
			clear(line)
			return nil, false
		}
	}
	return line, true
}
