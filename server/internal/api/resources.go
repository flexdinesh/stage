package api

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Machine and connection access on Teams v1 shared servers (docs/api.md
// "Machine and connection sharing", #893). Legacy servers and personal mode
// never enforce it and answer as before. A machine is visible to its owner,
// to machine grantees and, minimally, to holders of a grant on one of its
// connections; a worker-gateway machine agent sees its own registration
// only. Every check reads current grants (auth.Service.Inventory): cached
// defaults and connection snapshots are never authority.

// need is what a route requires of the caller on a machine or connection.
type need uint8

const (
	// needView: the machine or connection appears to the caller.
	needView need = iota + 1
	// needUse: launch on the connection, read its capabilities and
	// workspaces.
	needUse
	// needManage: add, configure and list a machine's connections and
	// harness setup (owner or machine grant).
	needManage
	// needOwner: rename, remove, update and share (the owner in person).
	needOwner
)

// resourceView is the caller's effective access for one request.
type resourceView struct {
	enforced bool
	// machine is a machine agent's own registration (zero for accounts).
	machine int64
	inv     auth.Inventory
}

// resourceView loads the caller's access when the server enforces it.
func (s *server) resourceView(ctx context.Context) (resourceView, error) {
	if !s.Teams.Enabled() || s.Access == nil {
		return resourceView{}, nil
	}
	v := resourceView{enforced: true}
	if _, ok := credentialFrom(ctx); ok {
		team, ok := teamFrom(ctx)
		if !ok {
			return v, auth.ErrTeamForbidden
		}
		inv, err := s.Access.service.Inventory(ctx, accountActor(ctx), team.ID)
		v.inv = inv
		return v, err
	}
	if actor, _ := principal.From(ctx); actor.Kind == principal.Agent && actor.MachineID != 0 && actor.AccountID == 0 {
		v.machine = actor.MachineID
	}
	return v, nil
}

// machineAgent reports a worker-gateway machine agent.
func (v resourceView) machineAgent() bool { return v.machine != 0 }

// machineVisible reports whether the machine appears to the caller.
func (v resourceView) machineVisible(id int64) bool {
	if !v.enforced {
		return true
	}
	if v.machineAgent() {
		return id == v.machine
	}
	return v.inv.Visible(id)
}

// wholeMachine reports access to the machine as a whole: its inventory,
// details and sibling connections.
func (v resourceView) wholeMachine(id int64) bool {
	if !v.enforced {
		return true
	}
	if v.machineAgent() {
		return id == v.machine
	}
	return v.inv.Machines[id].Use
}

// connectionVisible reports whether the connection of machine appears to the
// caller (use, for an account).
func (v resourceView) connectionVisible(id, machine int64) bool {
	if !v.enforced {
		return true
	}
	if v.machineAgent() {
		return machine == v.machine
	}
	_, ok := v.inv.Connections[id]
	return ok
}

// allowsMachine checks need on a machine: 404 when it is not visible, 403
// when it is but the caller lacks need. Machine agents only read.
func (v resourceView) allowsMachine(n need, id int64) error {
	if !v.enforced {
		return nil
	}
	if !v.machineVisible(id) {
		if v.machineAgent() {
			return resourceForbidden()
		}
		return fmt.Errorf("%w: machine %d not found", db.ErrNotFound, id)
	}
	var ok bool
	switch {
	case v.machineAgent():
		ok = n == needView || n == needUse
	case n == needView:
		ok = true
	case n == needUse, n == needManage:
		ok = v.inv.Machines[id].AddConnections
	case n == needOwner:
		ok = v.inv.Machines[id].Share
	}
	if !ok {
		return resourceForbidden()
	}
	return nil
}

// allowsConnection checks need on a connection of machine.
func (v resourceView) allowsConnection(n need, id, machine int64) error {
	if !v.enforced {
		return nil
	}
	if !v.connectionVisible(id, machine) {
		if v.machineAgent() {
			// A machine acts only for its own registration's connections.
			return resourceForbidden()
		}
		return fmt.Errorf("%w: connection %d not found", db.ErrNotFound, id)
	}
	var ok bool
	switch {
	case v.machineAgent():
		ok = n == needView || n == needUse
	case n == needView, n == needUse:
		ok = v.inv.Connections[id].Use
	case n == needManage:
		ok = v.inv.Connections[id].Configure
	case n == needOwner:
		ok = v.inv.Machines[machine].Share
	}
	if !ok {
		return resourceForbidden()
	}
	return nil
}

// joinScope is the team and issuer a pairing code or enrollment key is
// bound to on a Teams v1 shared server (#894): the request's verified team
// and the person's account. false on legacy servers and personal mode,
// which keep pre-Teams pairing.
func (s *server) joinScope(ctx context.Context) (db.JoinScope, bool) {
	if !s.Teams.Enabled() || s.Access == nil {
		return db.JoinScope{}, false
	}
	c, ok := credentialFrom(ctx)
	if !ok {
		return db.JoinScope{}, false
	}
	team, ok := teamFrom(ctx)
	if !ok {
		return db.JoinScope{}, false
	}
	return db.JoinScope{TeamID: team.ID, IssuerUserID: c.identity.Account.ID}, true
}

// ownerRequired refuses a machine grantee a change only the owner makes.
func ownerRequired() error {
	return &db.ForbiddenError{Code: "owner_required", Msg: "Only this machine's owner can replace, disconnect or remove its harness connections."}
}

// recheckSetup rechecks, under the (machine, kind) setup lock, that the
// caller may change kind's setup on machine (#894): the owner always; a
// machine grantee only while the machine has no configured active
// connection of kind, and never for a destructive change. Access is read
// again here, so a grant revoked while the request waited for the lock
// refuses it. Legacy servers, personal mode and a worker's own operator
// routes are unchanged.
func (s *server) recheckSetup(ctx context.Context, machine int64, kind string, destructive bool) error {
	if machineOperator(ctx) {
		return nil
	}
	v, err := s.resourceView(ctx)
	if err != nil || !v.enforced {
		return err
	}
	if v.machineAgent() {
		return resourceForbidden()
	}
	if err := v.allowsMachine(needManage, machine); err != nil {
		return err
	}
	if v.inv.Machines[machine].Share {
		return nil
	}
	if destructive {
		return ownerRequired()
	}
	id, identity, err := s.Store.ActiveConnectionIdentity(ctx, machine, kind)
	if err != nil {
		return err
	}
	if id != 0 && identity != "" {
		return ownerRequired()
	}
	return nil
}

func resourceForbidden() error {
	return &db.ForbiddenError{Code: "resource_forbidden", Msg: "You do not have access to do this on this machine or connection."}
}

// guardMachine wraps a machine route: the {id} path value's machine, or
// none, the local machine of the /api/harnesses aliases.
func (s *server) guardMachine(n need, fn func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.resourceView(r.Context())
		if err != nil || !v.enforced {
			if err != nil {
				return err
			}
			return fn(w, r)
		}
		id := s.Engine.Connections.Machines().DefaultID()
		if r.PathValue("id") != "" {
			if id, err = pathID(r); err != nil {
				return err
			}
		}
		if err := v.allowsMachine(n, id); err != nil {
			return err
		}
		return fn(w, r)
	}
}

// guardConnection wraps a connection route whose path value param names the
// connection.
func (s *server) guardConnection(n need, param string, fn func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.resourceView(r.Context())
		if err != nil || !v.enforced {
			if err != nil {
				return err
			}
			return fn(w, r)
		}
		id, err := strconv.ParseInt(r.PathValue(param), 10, 64)
		if err != nil || id < 1 {
			return db.Invalid("Choose a valid harness connection.")
		}
		c, err := s.Store.GetHarnessConnection(r.Context(), id)
		if err != nil {
			return err
		}
		if err := v.allowsConnection(n, id, c.MachineID); err != nil {
			return err
		}
		return fn(w, r)
	}
}
