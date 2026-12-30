package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

// ConnectionFacts returns the latest saved display facts without consulting a harness.
func (s *Store) ConnectionFacts(ctx context.Context, id int64) ([]execution.Fact, error) {
	data, err := read(ctx, s, func(tx store.Tx) (string, error) { return tx.Connections().ConnectionFacts(ctx, id) })
	if err != nil {
		return nil, err
	}
	var facts []execution.Fact
	if err := json.Unmarshal([]byte(data), &facts); err != nil {
		return nil, err
	}
	return facts, nil
}

// SaveConnectionFacts remembers a status report on its active connection.
func (s *Store) SaveConnectionFacts(ctx context.Context, id int64, facts []execution.Fact) error {
	if id == 0 || len(facts) == 0 {
		return nil
	}
	data, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	_, err = write(ctx, s, func(tx store.Tx) (struct{}, error) {
		return struct{}{}, tx.Connections().SaveConnectionFacts(ctx, id, string(data))
	})
	return err
}

// LocalMachine is the machine this server runs on (migration 0015).
const LocalMachine int64 = 1

// connectionCache is the last good read of harness_connections (a handful of
// rows). A row's machine and harness never change and its id is never reused,
// so superseded rows still answer those; whether it is active can change.
type connectionCache struct {
	mu   sync.Mutex
	rows []store.ConnectionRow
	// current: no write to the table finished since rows were read.
	current bool
	// writes counts invalidations. A reload that overlapped one may hold
	// older rows, so it is never cached.
	writes  uint64
	failing bool // the last reload failed (logged once per streak)
}

// snapshot is every connection. When a reload after a write fails, it returns
// the error with the last good rows, which that write superseded (none before
// the first good read).
func (s *Store) snapshot() ([]store.ConnectionRow, error) {
	c := &s.conns
	c.mu.Lock()
	rows, current, writes := c.rows, c.current, c.writes
	c.mu.Unlock()
	if current {
		return rows, nil
	}
	list, err := read(context.Background(), s, func(tx store.Tx) ([]store.ConnectionRow, error) { return tx.Connections().Rows(context.Background()) })
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if c.current {
			return c.rows, nil // another reader reloaded them
		}
		if !c.failing {
			slog.Warn("reload harness connections; keeping the last known ones", "known", len(c.rows), "err", err)
		}
		c.failing = true
		return c.rows, fmt.Errorf("read harness connections: %w", err)
	}
	c.failing = false
	if c.writes == writes {
		c.rows, c.current = list, true
	}
	return list, nil
}

// dropConnections makes the next read reload the connections. Call it after
// a write to harness_connections commits, never only before.
func (s *Store) dropConnections() {
	s.conns.mu.Lock()
	s.conns.writes++
	s.conns.current = false
	s.conns.mu.Unlock()
}

// ActiveID is the active connection of a harness on a machine (0 when none),
// from the last known rows when they can't be reloaded. A caller that acts on
// none, or starts work on the id, uses CurrentActiveID.
func (s *Store) ActiveID(machine int64, harness string) int64 {
	rows, _ := s.snapshot()
	return activeID(rows, machine, harness)
}

// CurrentActiveID is ActiveID, or the error when the connections can't be
// read now.
func (s *Store) CurrentActiveID(machine int64, harness string) (int64, error) {
	rows, err := s.snapshot()
	if err != nil {
		return 0, err
	}
	return activeID(rows, machine, harness), nil
}

func activeID(rows []store.ConnectionRow, machine int64, harness string) int64 {
	for _, c := range rows {
		if c.Machine == machine && c.Harness == harness && c.Active {
			return c.ID
		}
	}
	return 0
}

// ActiveConnection is one active harness connection.
type ActiveConnection struct {
	ID, Machine int64
	Harness     string
}

// ActiveConnections lists the active connection of every harness on every
// machine, by id, from the last known rows when they can't be reloaded. A
// caller that acts on a missing connection uses CurrentActiveConnections.
func (s *Store) ActiveConnections() []ActiveConnection {
	rows, _ := s.snapshot()
	return activeConnections(rows)
}

// CurrentActiveConnections is ActiveConnections, or the error when the
// connections can't be read now.
func (s *Store) CurrentActiveConnections() ([]ActiveConnection, error) {
	rows, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	return activeConnections(rows), nil
}

func activeConnections(rows []store.ConnectionRow) []ActiveConnection {
	var out []ActiveConnection
	for _, c := range rows {
		if c.Active {
			out = append(out, ActiveConnection{ID: c.ID, Machine: c.Machine, Harness: c.Harness})
		}
	}
	return out
}

// ConnectionMachine is the machine of a connection (0 when unknown). It
// errors only when the connection is not among the last known ones and they
// can't be reloaded.
func (s *Store) ConnectionMachine(id int64) (int64, error) {
	rows, err := s.snapshot()
	for _, c := range rows {
		if c.ID == id {
			return c.Machine, nil
		}
	}
	return 0, err
}

// Harness of a connection ("" when unknown, or not among the last known ones
// while they can't be reloaded).
func (s *Store) Harness(id int64) string {
	rows, _ := s.snapshot()
	for _, c := range rows {
		if c.ID == id {
			return c.Harness
		}
	}
	return ""
}

// ConnectionActive reports whether a connection is its harness's active one,
// or the error when the connections can't be read now.
func (s *Store) ConnectionActive(id int64) (bool, error) {
	rows, err := s.snapshot()
	if err != nil {
		return false, err
	}
	for _, c := range rows {
		if c.ID == id {
			return c.Active, nil
		}
	}
	return false, nil
}

type Switch = harness.Switch

// SwitchInstance makes the instance with identity the active connection of
// harness on machine. The same identity keeps the connection. A first
// identity can fill an unconfigured connection. Otherwise the existing
// connection retires with its work and the instance gets its proven retired
// connection back on the same machine or gets a new connection.
func (s *Store) SwitchInstance(ctx context.Context, machine int64, d harness.Descriptor, identity, label string, revive int64) (Switch, error) {
	kind := d.Kind
	if identity == "" && revive == 0 {
		return Switch{}, Invalid("an instance identity is required")
	}
	if revive != 0 && !d.ContinuityProof {
		return Switch{}, Invalid("this harness does not accept a connection selected by continuity proof")
	}
	if label == "" {
		label = identity
	}
	var out Switch
	err := s.writeConnectionIdentity(ctx, func(tx store.Tx) error {
		// Write may rerun fn (Postgres retry): start each run from scratch.
		out = Switch{}
		// One active connection per machine and kind: switches on a machine
		// serialize on its row.
		if err := tx.Machines().Lock(ctx, machine); err != nil {
			return err
		}
		c := tx.Connections()
		cur, err := c.Active(ctx, machine, kind)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		out.Old, out.New = cur.ID, cur.ID
		target := revive
		if target != 0 {
			ok, err := c.Restorable(ctx, target, machine, kind)
			if err != nil {
				return err
			}
			if !ok {
				return Conflict("That %s connection can no longer be restored.", d.Name)
			}
		} else {
			if cur.ID != 0 && cur.Identity == identity {
				return c.SetLabel(ctx, cur.ID, label)
			}
			if d.StableIdentity {
				id, err := c.RetiredWithIdentity(ctx, machine, kind, identity)
				if err != nil && !errors.Is(err, ErrNotFound) {
					return err
				}
				target = id
			}
		}
		if cur.ID == 0 {
			if target != 0 {
				out.New, out.Revived = target, true
				return c.Revive(ctx, target, label, identity)
			}
			out.New, err = c.Insert(ctx, machine, kind, identity, label, d.StableIdentity)
			return err
		}
		related, err := connectionReferenced(ctx, tx, cur.ID)
		if err != nil {
			return err
		}
		if target == 0 && cur.Identity == "" {
			return c.SetIdentity(ctx, cur.ID, identity, label)
		}
		if err := c.Retire(ctx, cur.ID); err != nil {
			return err
		}
		if target != 0 {
			if err := c.Revive(ctx, target, label, identity); err != nil {
				return err
			}
			out.New, out.Revived = target, true
		} else if out.New, err = c.InsertReplacement(ctx, machine, kind, identity, label, cur.AutoComplete, d.StableIdentity, cur.ID); err != nil {
			return err
		}
		out.Changed = true
		if err := c.FollowReplacement(ctx, cur.ID, out.New); err != nil {
			return err
		}
		if !related {
			return c.Delete(ctx, cur.ID)
		}
		return nil
	})
	s.dropConnections()
	return out, err
}

// Move is a connection whose instance now runs on another machine: Old is
// active there but holds the same stable identity as New, active elsewhere.
type Move = store.Move

// MovedConnections lists active connections whose stable identity is also the
// identity of an active connection of the same harness on another machine.
// Whether a pair really moved (Old disconnected, New connected) is a runtime
// question the caller answers before RetireConnection.
func (s *Store) MovedConnections(ctx context.Context) ([]Move, error) {
	return read(ctx, s, func(tx store.Tx) ([]Move, error) { return tx.Connections().Moved(ctx) })
}

// RetireConnection retires an active connection. A replacement can inherit
// the display default. Tasks and schedules keep their original connection.
// A replaced connection without references may be deleted.
func (s *Store) RetireConnection(ctx context.Context, id, replacement int64) error {
	err := s.writeConnectionIdentity(ctx, func(tx store.Tx) error {
		if err := lockMachineOf(ctx, tx, id); err != nil {
			return err
		}
		return retireTx(ctx, tx, id, replacement)
	})
	s.dropConnections()
	return err
}

func retireTx(ctx context.Context, tx store.Tx, id, replacement int64) error {
	c := tx.Connections()
	harness, active, err := c.RetireState(ctx, id)
	if err != nil {
		return err
	}
	if !active {
		return Conflict("This connection is already retired.")
	}
	if replacement != 0 {
		ok, err := c.IsActiveReplacement(ctx, replacement, harness, id)
		if err != nil {
			return err
		}
		if !ok {
			return Conflict("The replacement must be another active %s connection.", harness)
		}
		same, err := sameRegistrationOwner(ctx, tx, id, replacement)
		if err != nil {
			return err
		}
		if !same {
			return Conflict("The replacement must be a connection of the same team and owner.")
		}
	}
	related, err := connectionReferenced(ctx, tx, id)
	if err != nil {
		return err
	}
	if err := c.Retire(ctx, id); err != nil {
		return err
	}
	if replacement == 0 {
		return c.ClearDefault(ctx, id)
	}
	if err := c.FollowReplacement(ctx, id, replacement); err != nil {
		return err
	}
	if !related {
		return c.Delete(ctx, id)
	}
	return nil
}

// SetConnectionIdentity records the identity of the same instance after
// the module proves continuity.
func (s *Store) SetConnectionIdentity(ctx context.Context, id int64, identity, label string) error {
	if label == "" {
		label = identity
	}
	err := s.e.Write(ctx, func(tx store.Tx) error { return tx.Connections().SetIdentity(ctx, id, identity, label) })
	s.dropConnections()
	return err
}

// RetiredConnections lists the retired, not forgotten connections of a
// harness on machine, newest first.
func (s *Store) RetiredConnections(ctx context.Context, machine int64, harness string) ([]int64, error) {
	return read(ctx, s, func(tx store.Tx) ([]int64, error) { return tx.Connections().Retired(ctx, machine, harness) })
}

// ForgetConnection lets go of a retired connection. Its history stays: tasks
// keep it and its label. It can no longer be restored, its project bindings
// no longer ask for repair, and its grouped workspace rows remain historical.
// A connection nothing references is deleted outright.
func (s *Store) ForgetConnection(ctx context.Context, id int64) error {
	err := s.writeConnectionIdentity(ctx, func(tx store.Tx) error {
		if err := lockMachineOf(ctx, tx, id); err != nil {
			return err
		}
		return forgetTx(ctx, tx, id)
	})
	s.dropConnections()
	return err
}

// RetireAndForget lets go of an active connection the caller found
// disconnected: it retires (RetireConnection without a replacement) and is
// forgotten (ForgetConnection) at once.
func (s *Store) RetireAndForget(ctx context.Context, id int64) error {
	err := s.writeConnectionIdentity(ctx, func(tx store.Tx) error {
		if err := lockMachineOf(ctx, tx, id); err != nil {
			return err
		}
		if err := retireTx(ctx, tx, id, 0); err != nil {
			return err
		}
		return forgetTx(ctx, tx, id)
	})
	s.dropConnections()
	return err
}

// Connection changes can remove evidence or disable automatic moves. Keep
// the affected stored resolutions consistent with the connection change.
func (s *Store) writeConnectionIdentity(ctx context.Context, fn func(store.Tx) error) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		return resolveAll(ctx, tx)
	})
}

func forgetTx(ctx context.Context, tx store.Tx, id int64) error {
	c := tx.Connections()
	active, forgotten, err := c.ForgetState(ctx, id)
	if errors.Is(err, ErrNotFound) || (err == nil && forgotten) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if active {
		return Conflict("This connection is in use. Only a replaced connection can be forgotten.")
	}
	referenced, err := c.Referenced(ctx, id)
	if err != nil {
		return err
	}
	if !referenced {
		if err := c.DeleteBindings(ctx, id); err != nil {
			return err
		}
		return c.Delete(ctx, id)
	}
	return c.Forget(ctx, id)
}

// connectionUsable refuses new work on an unknown or replaced connection.
func connectionUsable(ctx context.Context, tx store.Tx, id int64) error {
	if err := requireConnection(ctx, tx, id); err != nil {
		return err
	}
	active, err := tx.Connections().IsActive(ctx, id)
	if err != nil {
		return err
	}
	if !active {
		return ConnectionRetired()
	}
	return nil
}

// sameRegistrationOwner: connections a and b are on registrations of the
// same team and owner, so a replacement never crosses them (#894). An
// unmapped machine counts as a legacy one (the default team, user 1), as in
// Connections.Moved.
func sameRegistrationOwner(ctx context.Context, tx store.Tx, a, b int64) (bool, error) {
	ma, err := tx.Connections().MachineOf(ctx, a)
	if err != nil {
		return false, err
	}
	mb, err := tx.Connections().MachineOf(ctx, b)
	if err != nil {
		return false, err
	}
	return sameMachineOwner(ctx, tx, ma, mb)
}

func sameMachineOwner(ctx context.Context, tx store.Tx, a, b int64) (bool, error) {
	type key struct{ team, owner int64 }
	of := func(machine int64) (key, error) {
		reg, err := tx.Scopes().Registration(ctx, machine)
		if errors.Is(err, ErrNotFound) {
			team, err := tx.Access().DefaultTeam(ctx)
			return key{team.ID, 1}, err
		}
		return key{reg.TeamID, reg.OwnerUserID}, err
	}
	ka, err := of(a)
	if err != nil {
		return false, err
	}
	kb, err := of(b)
	return ka == kb, err
}

// SameMachineOwner reports whether machines a and b are registered to the
// same team and owner.
func (s *Store) SameMachineOwner(ctx context.Context, a, b int64) (bool, error) {
	return read(ctx, s, func(tx store.Tx) (bool, error) { return sameMachineOwner(ctx, tx, a, b) })
}

// lockMachineOf locks the machine of connection id (a connection switch,
// retire or forget changes which connection is active on it). An unknown
// connection locks nothing; the caller reports it.
func lockMachineOf(ctx context.Context, tx store.Tx, id int64) error {
	machine, err := tx.Connections().MachineOf(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Machines().Lock(ctx, machine)
}
