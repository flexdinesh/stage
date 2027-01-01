package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/auth"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// Machines and worker auth (docs/api.md "Machines", docs/runtime.md
// "Worker routes"). /api/machines is ordinary API, behind the deployment's
// authenticating proxy. /api/worker/* is called by `stage worker` on a
// remote machine: the proxy lets it through, and the pairing code (join) or
// the machine token (every other route) is its auth.

// machineInfoJSON is a machine in /api/machines.
type machineInfoJSON struct {
	ID            int64  `json:"id"`
	Label         string `json:"label"`
	Color         string `json:"color"`
	ColorOverride string `json:"colorOverride,omitempty"`
	// Icon is the icon the machine shows: the owner's choice (IconOverride),
	// else its operating system when it has one, else its form factor (null
	// when unknown, ADR 0032).
	Icon         *string `json:"icon"`
	IconOverride string  `json:"iconOverride,omitempty"`
	// FormFactor is laptop, desktop or server: the owner's choice, else what
	// the machine reports (null when unknown, ADR 0032).
	FormFactor         *string `json:"formFactor"`
	FormFactorOverride string  `json:"formFactorOverride,omitempty"`
	// Kind is local (this server's machine, id 1) or remote (a worker).
	Kind string `json:"kind"`
	// Online: local always; remote while its worker channel is live.
	Online bool `json:"online"`
	// Status reflects the worker channel handshake and presence.
	Status       string     `json:"status"`
	StatusReason string     `json:"statusReason,omitempty"`
	LastSeenAt   *time.Time `json:"lastSeenAt"`
	// Version is the build the machine runs (null when unknown).
	Version *string `json:"version"`
	// OS is the OS the machine reports: macos, linux or other (null when
	// unknown, ADR 0032).
	OS *string `json:"os"`
	// Distro is the os-release ID a Linux machine reports (null when unknown).
	Distro *string `json:"distro"`
	// CLI is the Stage CLI on the machine's PATH: the server's own for the
	// local machine, the name its worker last reported for a remote one,
	// else inferred from its version (CLIInferred).
	CLI         string                 `json:"cli"`
	CLIInferred bool                   `json:"cliInferred"`
	CreatedBy   int64                  `json:"createdBy"`
	CreatedAt   time.Time              `json:"createdAt"`
	Connections []db.MachineConnection `json:"connections"`
	// Build is the build the machine runs: the server's own for the local
	// machine, what a connected worker reports (null when unknown).
	Build *buildJSON `json:"build"`
	// Update is a remote machine's update state (null for the local
	// machine, which updates only when someone runs it).
	Update *updateJSON `json:"update"`
	// Skill is the Stage skill of the machine's agents (null: unknown, or the
	// machine does not manage it; ADR 0047).
	Skill *agentskill.State `json:"skill"`
	// Load is how loaded the machine is (ADR 0038).
	Load machineLoadJSON `json:"load"`
	// RunLimit is how many runs hold back Auto starts there (null: no limit;
	// ADR 0040).
	RunLimit *int `json:"runLimit"`
	// Elevated is whether commands can be requested there: ask or off (ADR
	// 0048).
	Elevated string `json:"elevated"`
	// Busy says why the machine is busy: at its run limit, or loaded (null:
	// it is not busy).
	Busy *string `json:"busy"`
	// Access is the caller's effective access (Teams v1 shared servers).
	Access *machineAccessJSON `json:"access,omitempty"`
}

// Machine statuses.
const (
	machineOnline      = "online"
	machineOffline     = "offline"
	machineNegotiating = "negotiating"
	machineNeedsUpdate = "needs_update"
)

func (s *server) toMachineJSON(ctx context.Context, m db.MachineInfo) machineInfoJSON {
	out := machineInfoJSON{
		ID: m.ID, Label: m.Label, Kind: "remote", Status: machineOffline, LastSeenAt: m.LastSeenAt,
		Color: m.Color, ColorOverride: m.ColorOverride, IconOverride: m.IconOverride, FormFactorOverride: db.MachineFormFactorOverride(m),
		CreatedBy: m.CreatedBy, CreatedAt: m.CreatedAt, Connections: m.Connections, RunLimit: m.RunLimit, Elevated: m.Elevated,
	}
	version := m.Version
	if m.ID == s.Engine.Connections.Machines().DefaultID() {
		out.Kind, out.Online, out.Status, version = "local", true, machineOnline, buildinfo.Version
	} else {
		p := s.Channels.Presence(m.ID)
		if !p.LastSeen.IsZero() && (out.LastSeenAt == nil || p.LastSeen.After(*out.LastSeenAt)) {
			t := p.LastSeen.UTC()
			out.LastSeenAt = &t
		}
		switch {
		case p.Online:
			out.Online, out.Status = true, machineOnline
			if p.Version != "" {
				version = p.Version
			}
		case p.NeedsUpdate != nil:
			out.Status = machineNeedsUpdate
			out.StatusReason = p.NeedsUpdate.Reason
			if !p.NeedsUpdate.ServerOlder {
				out.StatusReason = fmt.Sprintf("Update Stage on %s. Its worker channel protocol is older than the main machine's.", m.Label)
			}
			if p.NeedsUpdate.Version != "" {
				version = p.NeedsUpdate.Version
			}
		case p.Negotiating:
			out.Status, out.StatusReason = machineNegotiating, "The Stage worker is negotiating capabilities and preparing harness setup."
			if p.Version != "" {
				version = p.Version
			}
		}
	}
	if version != "" {
		out.Version = &version
	}
	if m.OS != "" {
		os := m.OS
		out.OS = &os
	}
	if m.OS == db.OSLinux && m.Distro != "" {
		out.Distro = &m.Distro
	}
	if m.FormFactor != "" {
		out.FormFactor = &m.FormFactor
	}
	if icon := db.MachineIcon(m); icon != "" {
		out.Icon = &icon
	}
	switch {
	case out.Kind == "local":
		out.CLI = s.cliName()
	case m.CLI != "":
		out.CLI = m.CLI
	default:
		out.CLI, out.CLIInferred = inferredCLI(version, buildinfo.Identity), true
	}
	s.machineUpdate(ctx, m, &out)
	out.Skill = s.machineSkill(m.ID)
	out.Load.Load = s.Load.Load(m.ID, out.Online || out.Status == machineNegotiating)
	return out
}

func (s *server) listMachines(w http.ResponseWriter, r *http.Request) error {
	v, err := s.resourceView(r.Context())
	if err != nil {
		return err
	}
	ms, err := s.Store.ListMachines(r.Context())
	if err != nil {
		return err
	}
	out := []any{}
	for _, m := range ms {
		if v.machineVisible(m.ID) {
			view, err := s.machineView(r.Context(), v, m)
			if err != nil {
				return err
			}
			out = append(out, view)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"machines": out})
	return nil
}

// machineAccessJSON is the caller's effective access to a machine (Teams v1
// shared servers only).
type machineAccessJSON struct {
	Use            bool               `json:"use"`
	AddConnections bool               `json:"addConnections"`
	Share          bool               `json:"share"`
	Sources        []auth.GrantSource `json:"sources"`
	Owner          accessOwnerJSON    `json:"owner"`
	// Shared summarizes the machine's own grants, for its owner only.
	Shared *accessSharedJSON `json:"shared,omitempty"`
}

// accessOwnerJSON is a registration's owner as every member who sees it may
// know them (#906).
type accessOwnerJSON struct {
	UserID      int64  `json:"userId"`
	DisplayName string `json:"displayName"`
}

// accessSharedJSON summarizes a resource's direct grants for its owner.
type accessSharedJSON struct {
	Team    bool `json:"team"`
	Members int  `json:"members"`
}

func viewOwner(o auth.Owner) accessOwnerJSON {
	return accessOwnerJSON{UserID: o.UserID, DisplayName: o.DisplayName}
}

func viewShared(s *auth.Sharing) *accessSharedJSON {
	if s == nil {
		return nil
	}
	return &accessSharedJSON{Team: s.Team, Members: s.Members}
}

// machineMinimalJSON is a machine seen only through grants on some of its
// connections: what a destination needs, without inventory, version,
// settings, sibling connections or grants.
type machineMinimalJSON struct {
	ID          int64                  `json:"id"`
	Label       string                 `json:"label"`
	Color       string                 `json:"color"`
	Icon        *string                `json:"icon"`
	FormFactor  *string                `json:"formFactor"`
	Kind        string                 `json:"kind"`
	Online      bool                   `json:"online"`
	Status      string                 `json:"status"`
	Load        machineLevelJSON       `json:"load"`
	Busy        *string                `json:"busy"`
	Connections []db.MachineConnection `json:"connections"`
	Access      machineAccessJSON      `json:"access"`
}

// machineView is m as the caller may see it: the full machine (with access
// when enforced), or the minimal view for connection-only access.
func (s *server) machineView(ctx context.Context, v resourceView, m db.MachineInfo) (any, error) {
	if !v.enforced {
		out := s.toMachineJSON(ctx, m)
		return out, s.ownerLoad(ctx, m, &out, true)
	}
	conns := []db.MachineConnection{}
	for _, c := range m.Connections {
		if v.connectionVisible(c.ID, m.ID) {
			conns = append(conns, c)
		}
	}
	m.Connections = conns
	access := machineAccessJSON{Sources: []auth.GrantSource{}}
	if a, ok := v.inv.Machines[m.ID]; ok {
		access = machineAccessJSON{Use: a.Use, AddConnections: a.AddConnections, Share: a.Share, Sources: a.Sources,
			Owner: viewOwner(a.Owner), Shared: viewShared(a.Shared)}
		if access.Sources == nil {
			access.Sources = []auth.GrantSource{}
		}
	}
	if v.wholeMachine(m.ID) {
		out := s.toMachineJSON(ctx, m)
		owner := !v.machineAgent() && access.Share
		if !v.machineAgent() {
			out.Access = &access
		}
		return out, s.ownerLoad(ctx, m, &out, owner)
	}
	full := s.toMachineJSON(ctx, m)
	if err := s.ownerLoad(ctx, m, &full, false); err != nil {
		return nil, err
	}
	return machineMinimalJSON{ID: m.ID, Label: m.Label, Color: m.Color, Icon: full.Icon, FormFactor: full.FormFactor, Kind: full.Kind, Online: full.Online, Status: full.Status, Load: machineLevelJSON{Level: full.Load.Level}, Busy: full.Busy, Connections: conns, Access: access}, nil
}

func (s *server) writeMachine(w http.ResponseWriter, r *http.Request, id int64) error {
	v, err := s.resourceView(r.Context())
	if err != nil {
		return err
	}
	if err := v.allowsMachine(needView, id); err != nil {
		return err
	}
	m, err := s.Store.GetMachineInfo(r.Context(), id)
	if err != nil {
		return err
	}
	view, err := s.machineView(r.Context(), v, m)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, view)
	return nil
}

func (s *server) getMachine(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return s.writeMachine(w, r, id)
}

func (s *server) patchMachine(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var body struct {
		Label        db.Optional[string] `json:"label"`
		UpdatePolicy db.Optional[string] `json:"updatePolicy"`
		Color        db.Optional[string] `json:"color"`
		Icon         db.Optional[string] `json:"icon"`
		FormFactor   db.Optional[string] `json:"formFactor"`
		RunLimit     db.Optional[int]    `json:"runLimit"`
		Elevated     db.Optional[string] `json:"elevated"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	if body.Elevated.Set {
		if body.RunLimit.Set || body.Icon.Set || body.FormFactor.Set || body.Color.Set || body.Label.Set || body.UpdatePolicy.Set {
			return db.Invalid("Send elevated separately from the other fields.")
		}
		if err := s.Store.SetMachineElevated(r.Context(), id, body.Elevated.V); err != nil {
			return err
		}
		return s.writeMachine(w, r, id)
	}
	if body.RunLimit.Set {
		if body.Icon.Set || body.FormFactor.Set || body.Color.Set || body.Label.Set || body.UpdatePolicy.Set {
			return db.Invalid("Send runLimit separately from the other fields.")
		}
		if err := s.Store.SetMachineRunLimit(r.Context(), id, body.RunLimit.Ptr()); err != nil {
			return err
		}
		s.treeChanged() // a raised limit can start what waits
		return s.writeMachine(w, r, id)
	}
	if body.Icon.Set {
		if body.FormFactor.Set || body.Color.Set || body.Label.Set || body.UpdatePolicy.Set {
			return db.Invalid("Send icon separately from the other fields.")
		}
		if body.Icon.Null || body.Icon.V == "" {
			return db.Invalid("Send an icon or auto.")
		}
		if err := s.Store.SetMachineIcon(r.Context(), id, body.Icon.V); err != nil {
			return err
		}
		return s.writeMachine(w, r, id)
	}
	if body.FormFactor.Set {
		if body.Color.Set || body.Label.Set || body.UpdatePolicy.Set {
			return db.Invalid("Send formFactor separately from the other fields.")
		}
		if body.FormFactor.Null || body.FormFactor.V == "" {
			return db.Invalid("Send a form factor or auto.")
		}
		if err := s.Store.SetMachineFormFactorOverride(r.Context(), id, body.FormFactor.V); err != nil {
			return err
		}
		return s.writeMachine(w, r, id)
	}
	if body.Color.Set {
		if body.Label.Set || body.UpdatePolicy.Set {
			return db.Invalid("Send color separately from label and updatePolicy.")
		}
		if body.Color.Null || body.Color.V == "" {
			return db.Invalid("Send a color preset or auto.")
		}
		if err := s.Store.SetMachineColor(r.Context(), id, body.Color.V); err != nil {
			return err
		}
		return s.writeMachine(w, r, id)
	}
	label, policy := body.Label.Ptr(), body.UpdatePolicy.Ptr()
	if label == nil && policy == nil {
		return db.Invalid("Send label, updatePolicy, both, or color, icon, formFactor, runLimit or elevated alone.")
	}
	if policy != nil && id == s.Engine.Connections.Machines().DefaultID() {
		return &db.ConflictError{Code: "local_machine", Msg: "This computer runs the Stage server: it updates only when you update Stage here."}
	}
	if label != nil {
		if err := s.Store.RenameMachine(r.Context(), id, *label); err != nil {
			return err
		}
	}
	if policy != nil {
		if err := s.Store.SetMachineUpdatePolicy(r.Context(), id, *policy); err != nil {
			return err
		}
		go s.Updates.Reconcile(context.WithoutCancel(r.Context()), id)
	}
	return s.writeMachine(w, r, id)
}

func (s *server) removeMachine(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.Store.RemoveMachine(r.Context(), id); err != nil {
		return err
	}
	// Revocation is immediate: its open channel ends now.
	s.Channels.Close(id)
	if s.Machines != nil {
		s.Machines.Leave(id)
	}
	s.Load.Forget(id)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removedMachines is GET /api/machines/removed: removed remote machines a
// pairing code can re-pair (ADR 0032), most recently removed first.
func (s *server) removedMachines(w http.ResponseWriter, r *http.Request) error {
	v, err := s.resourceView(r.Context())
	if err != nil {
		return err
	}
	out := []db.RemovedMachine{}
	var ms []db.RemovedMachine
	if scope, ok := s.joinScope(r.Context()); ok {
		// On Teams v1 shared servers only the owner re-pairs a removed
		// registration of the request's team (#894).
		ms, err = s.Store.ListTeamRemovedMachines(r.Context(), scope)
	} else if !v.machineAgent() {
		ms, err = s.Store.ListRemovedMachines(r.Context())
	}
	if err != nil {
		return err
	}
	out = append(out, ms...)
	writeJSON(w, http.StatusOK, map[string]any{"machines": out})
	return nil
}

// pairingJSON is POST /api/machines/pairings. Code is shown only here.
type pairingJSON struct {
	// ID names the code in GET/DELETE /api/machines/pairings/{id}.
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expiresAt"`
	// Link is STAGE_PUBLIC_URL/join#<code>: the server and the code in one
	// value (the fragment never reaches a server or proxy log).
	Link string `json:"link"`
	// Command joins a machine as a worker with Link.
	Command string `json:"command"`
	// CLI is the Stage CLI name a worker installed with Install has (this
	// server's identity).
	CLI string `json:"cli"`
	// Install installs Stage Worker pinned to this server's build on
	// the machine to add ("" when the build cannot be pinned).
	Install string `json:"install"`
}

// PairingLink is the join link for code on the server at publicURL.
func PairingLink(publicURL, code string) string {
	return strings.TrimRight(publicURL, "/") + "/join#" + code
}

func (s *server) createPairing(w http.ResponseWriter, r *http.Request) error {
	public := strings.TrimRight(s.Config.PublicURL, "/")
	if public == "" {
		return &db.ConflictError{Code: "public_url_required", Msg: "Set STAGE_PUBLIC_URL to the address workers use to reach this server, then add the machine again."}
	}
	var body struct {
		Label string `json:"label"`
		// MachineID re-pairs that removed machine (ADR 0032).
		MachineID *int64 `json:"machineId"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	var p db.Pairing
	var err error
	if scope, ok := s.joinScope(r.Context()); ok {
		// Bound to the request's team and the issuer (#894).
		p, err = s.Store.CreateTeamPairing(r.Context(), scope, body.Label, body.MachineID)
	} else if body.MachineID != nil {
		p, err = s.Store.CreateRepairing(r.Context(), *body.MachineID, body.Label)
	} else {
		p, err = s.Store.CreatePairing(r.Context(), body.Label)
	}
	if err != nil {
		return err
	}
	link := PairingLink(public, p.Code)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, pairingJSON{ID: p.ID, Code: p.Code, Label: p.Label, ExpiresAt: p.ExpiresAt, Link: link,
		Command: buildinfo.Identity + " worker join " + link, CLI: buildinfo.Identity, Install: workerInstall(s.Updates.Main())})
	return nil
}

// pairingStatusJSON is GET /api/machines/pairings/{id}: never the code.
type pairingStatusJSON struct {
	ID int64 `json:"id"`
	// State is waiting (redeemable), joined or expired.
	State     string    `json:"state"`
	ExpiresAt time.Time `json:"expiresAt"`
	// MachineID is the machine a joined code added (null otherwise).
	MachineID *int64 `json:"machineId"`
}

func (s *server) pairingStatus(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var p db.PairingState
	if scope, ok := s.joinScope(r.Context()); ok {
		p, err = s.Store.TeamPairingStatus(r.Context(), scope, id)
	} else {
		p, err = s.Store.PairingStatus(r.Context(), id)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, pairingStatusJSON{ID: p.ID, State: p.State, ExpiresAt: p.ExpiresAt, MachineID: p.MachineID})
	return nil
}

func (s *server) revokePairing(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if scope, ok := s.joinScope(r.Context()); ok {
		err = s.Store.RevokeTeamPairing(r.Context(), scope, id)
	} else {
		err = s.Store.RevokePairing(r.Context(), id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// joinJSON is POST /api/worker/join. Token is shown only here.
type joinJSON struct {
	MachineID int64  `json:"machineId"`
	Label     string `json:"label"`
	Token     string `json:"token"`
	// Restored: the join brought a removed machine back (ADR 0032).
	Restored bool `json:"restored"`
	// Rotated: an enrollment key join gave a joined machine whose worker
	// was gone a new token (ADR 0034).
	Rotated bool `json:"rotated"`
}

// joinWorker redeems a pairing code or an enrollment key for a machine and
// its token: a new machine, a removed one its fingerprint header or the
// code names, or (a key) a joined one whose worker channel is not live.
func (s *server) joinWorker(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Code    string `json:"code"`
		Key     string `json:"key"`
		Label   string `json:"label"`
		Version string `json:"version"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	g, err := s.Store.RedeemJoin(r.Context(), db.JoinRequest{
		Code: body.Code, Key: body.Key, Label: body.Label, Version: body.Version,
		Fingerprint: r.Header.Get(workerchan.FingerprintHeader),
		// Shared servers register the machine in the code's team, owned by
		// its issuer (#894); personal pairing keeps the plain join.
		Shared: s.Access != nil,
		Live: func(machine int64) bool {
			p := s.Channels.Presence(machine)
			return p.Online || p.Negotiating
		},
	})
	if err != nil {
		return err
	}
	if g.Rotated {
		// The old token is revoked; a session it left behind ends now.
		s.Channels.Close(g.MachineID)
	}
	if s.Machines != nil {
		s.Machines.Join(g.MachineID)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, joinJSON{MachineID: g.MachineID, Label: g.Label, Token: g.Token, Restored: g.Restored, Rotated: g.Rotated})
	return nil
}

// enrollmentKeyJSON is an enrollment key in /api/machines/enrollment-keys,
// never its secret.
type enrollmentKeyJSON struct {
	ID        int64      `json:"id"`
	Label     string     `json:"label"`
	CreatedBy int64      `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
	// MaxUses caps the machines it adds (null: no limit); Uses counts them.
	MaxUses *int64 `json:"maxUses"`
	Uses    int64  `json:"uses"`
	// UpdatePolicy is the update policy of the machines it adds ("": the
	// default).
	UpdatePolicy string     `json:"updatePolicy"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	// Expired: past ExpiresAt; it no longer joins machines.
	Expired bool `json:"expired"`
}

func enrollmentKeyOut(k db.EnrollmentKey, now time.Time) enrollmentKeyJSON {
	return enrollmentKeyJSON{ID: k.ID, Label: k.Label, CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt, ExpiresAt: k.ExpiresAt,
		MaxUses: k.MaxUses, Uses: k.Uses, UpdatePolicy: k.UpdatePolicy, LastUsedAt: k.LastUsedAt,
		Expired: k.ExpiresAt != nil && !k.ExpiresAt.After(now)}
}

// newEnrollmentKeyJSON is POST /api/machines/enrollment-keys. Key is shown
// only here.
type newEnrollmentKeyJSON struct {
	enrollmentKeyJSON
	Key string `json:"key"`
	// URL is STAGE_PUBLIC_URL: the address a worker joins.
	URL string `json:"url"`
	// Command joins a machine with the key saved in a file.
	Command string `json:"command"`
	CLI     string `json:"cli"`
	// Install installs Stage Worker pinned to this server's build (""
	// when the build cannot be pinned).
	Install string `json:"install"`
}

// EnrollmentKeyFile is the path the key command suggests for the key file.
const EnrollmentKeyFile = "/run/secrets/stage-enrollment-key"

func (s *server) createEnrollmentKey(w http.ResponseWriter, r *http.Request) error {
	public := strings.TrimRight(s.Config.PublicURL, "/")
	if public == "" {
		return &db.ConflictError{Code: "public_url_required", Msg: "Set STAGE_PUBLIC_URL to the address workers use to reach this server, then create the key again."}
	}
	var body struct {
		Label        string     `json:"label"`
		ExpiresAt    *time.Time `json:"expiresAt"`
		MaxUses      *int64     `json:"maxUses"`
		UpdatePolicy string     `json:"updatePolicy"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	in := db.EnrollmentKeyInput{Label: body.Label, ExpiresAt: body.ExpiresAt, MaxUses: body.MaxUses, UpdatePolicy: body.UpdatePolicy}
	var k db.NewEnrollmentKey
	var err error
	if scope, ok := s.joinScope(r.Context()); ok {
		k, err = s.Store.CreateTeamEnrollmentKey(r.Context(), scope, in)
	} else {
		k, err = s.Store.CreateEnrollmentKey(r.Context(), in)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, newEnrollmentKeyJSON{enrollmentKeyJSON: enrollmentKeyOut(k.EnrollmentKey, time.Now()), Key: k.Key, URL: public,
		Command: buildinfo.Identity + " worker join " + public + " --key-file " + EnrollmentKeyFile, CLI: buildinfo.Identity, Install: workerInstall(s.Updates.Main())})
	return nil
}

func (s *server) listEnrollmentKeys(w http.ResponseWriter, r *http.Request) error {
	var ks []db.EnrollmentKey
	var err error
	if scope, ok := s.joinScope(r.Context()); ok {
		ks, err = s.Store.ListTeamEnrollmentKeys(r.Context(), scope)
	} else {
		ks, err = s.Store.ListEnrollmentKeys(r.Context())
	}
	if err != nil {
		return err
	}
	now := time.Now()
	out := make([]enrollmentKeyJSON, len(ks))
	for i, k := range ks {
		out[i] = enrollmentKeyOut(k, now)
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": out})
	return nil
}

func (s *server) revokeEnrollmentKey(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if scope, ok := s.joinScope(r.Context()); ok {
		err = s.Store.RevokeTeamEnrollmentKey(r.Context(), scope, id)
	} else {
		err = s.Store.RevokeEnrollmentKey(r.Context(), id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// workerMachine is GET /api/worker/machine: the machine the token names.
func (s *server) workerMachine(w http.ResponseWriter, r *http.Request) error {
	id, ok := workerMachineID(r.Context())
	if !ok {
		return db.ErrInvalidMachineToken
	}
	m, err := s.Store.GetMachineInfo(r.Context(), id)
	if err != nil {
		return err
	}
	// The token's own machine: never a Teams resource view.
	writeJSON(w, http.StatusOK, s.toMachineJSON(r.Context(), m))
	return nil
}

type workerMachineKey struct{}

type machineOperatorKey struct{}

// operator marks a worker harness route (/api/worker/harnesses...): the
// token holder sets up its own machine's harnesses as that machine's
// operator, with the setup actions a user may run (ADR 0034). The agent
// gateway, which any local process reaches without the token, still refuses
// setup changes (gatewayForbidden).
func operator(fn func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		return fn(w, r.WithContext(context.WithValue(r.Context(), machineOperatorKey{}, true)))
	}
}

// machineOperator reports whether ctx is a worker harness route's.
func machineOperator(ctx context.Context) bool {
	v, _ := ctx.Value(machineOperatorKey{}).(bool)
	return v
}

// workerMachineID is the machine principal bearer auth put on ctx.
func workerMachineID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(workerMachineKey{}).(int64)
	return id, ok
}

// WorkerPrefix is the path prefix of worker routes: the only routes a
// machine token is accepted on, and the only ones an authenticating proxy
// passes through without user auth.
const WorkerPrefix = "/api/worker/"

// bearer is the Authorization Bearer credential ("" when none).
func bearer(r *http.Request) string {
	scheme, cred, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(cred)
}

// RejectMachineTokens refuses a machine token on any route but worker
// routes (401). Other Authorization values (an authenticating proxy's own)
// pass untouched.
func RejectMachineTokens(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, WorkerPrefix) && db.IsMachineToken(bearer(r)) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "machine tokens are accepted only on " + WorkerPrefix + "*", "code": "machine_token_not_accepted"})
			return
		}
		h.ServeHTTP(w, r)
	})
}

// worker guards a worker route. Channel routes negotiate their own protocol.
// Other worker routes check the product API version. Authenticated routes
// require a machine token; join accepts only a pairing code.
func (s *server) worker(authed, checkAPI, pendingOK bool, fn func(http.ResponseWriter, *http.Request) error) http.Handler {
	want := strconv.Itoa(buildinfo.APIVersion)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Access != nil {
			w.Header().Set("Cache-Control", "private, no-store")
			if s.Access.Pending() && !pendingOK {
				pending(w)
				return
			}
			if _, dispatched := principal.From(r.Context()); dispatched || !guard.PrivatePeer(r) {
				accessError(w, http.StatusForbidden, "principal_forbidden", "Use the Stage server's worker endpoint.")
				return
			}
		}
		if got := r.Header.Get(buildinfo.APIVersionHeader); checkAPI && got != want {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": fmt.Sprintf("API version mismatch: this server speaks %s, the worker sent %q; install the same Stage version on both", want, got),
				"code":  "api_version_mismatch",
			})
			return
		}
		ctx := r.Context()
		switch {
		case !authed && r.Header.Get("Authorization") != "":
			writeError(w, http.StatusBadRequest, "join takes only a pairing code or an enrollment key in its body; send no Authorization header")
			return
		case authed:
			tok := bearer(r)
			if tok == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="stage-worker"`)
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a machine token is required", "code": "machine_token_required"})
				return
			}
			id, err := s.Store.AuthenticateMachine(ctx, tok)
			if err != nil {
				s.writeErr(w, r, err)
				return
			}
			ctx = context.WithValue(ctx, workerMachineKey{}, id)
			ctx = principal.With(ctx, principal.Actor{Kind: principal.Machine, MachineID: id})
		}
		if err := fn(w, r.WithContext(ctx)); err != nil {
			s.writeErr(w, r, err)
		}
	})
}

// writeAuthErr maps credential errors to 401 (false when err is another
// error).
func writeAuthErr(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, db.ErrInvalidMachineToken):
		w.Header().Set("WWW-Authenticate", `Bearer realm="stage-worker", error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error(), "code": "machine_token_invalid"})
	case errors.Is(err, db.ErrInvalidPairing):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error(), "code": "pairing_code_invalid"})
	case errors.Is(err, db.ErrInvalidEnrollmentKey):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error(), "code": "enrollment_key_invalid"})
	default:
		return false
	}
	return true
}

// machineReachable reports whether the local host or a ready worker can answer.
func (s *server) machineReachable(machine int64) bool {
	m, ok := s.Engine.Connections.Machines().Get(machine)
	return ok && m.Online()
}
