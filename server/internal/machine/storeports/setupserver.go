package storeports

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// ServeSetup answers worker setup calls through the authenticated machine's
// ports. The modules define the allowed public settings. switched runs when
// a connection is created or replaced and may be nil.
func ServeSetup(hub *workerchan.Hub, ports func(machineID int64) Ports, switched func(machineID int64, sw db.Switch), modules []harness.Module) {
	validators := make(map[string]func(json.RawMessage) error, len(modules))
	for _, mod := range modules {
		validators[mod.Descriptor.Kind] = mod.ValidateSettings
	}
	initializing := []string{
		remote.KindSetupSnapshot, remote.KindSettingsGet, remote.KindStatusError, remote.KindIdentityActive, remote.KindIdentityActiveIdentity,
		remote.KindIdentitySet, remote.KindIdentitySwitch,
	}
	writes := []string{remote.KindSettingsSave, remote.KindStatusError, remote.KindIdentitySet, remote.KindIdentitySwitch}
	handle := func(kind string, fn func(ctx context.Context, p Ports, body json.RawMessage) (any, error)) {
		register := hub.Handle
		if slices.Contains(initializing, kind) {
			register = hub.HandleInitialization
		}
		write := slices.Contains(writes, kind)
		register(kind, func(ctx context.Context, machineID int64, env workerchan.Envelope) (any, error) {
			p := ports(machineID)
			if write && !hub.Attached(machineID, workerchan.CallingSession(ctx)) {
				// A replaced attachment's in-flight call never writes (#894).
				return nil, workerchan.ErrReplaced
			}
			out, err := fn(ctx, p, env.Body)
			if err != nil {
				return nil, remote.EncodeSetupError(err)
			}
			return out, nil
		})
	}
	settings := func(ctx context.Context, p Ports, kind string) (json.RawMessage, error) {
		validate := validators[kind]
		if validate == nil {
			return nil, db.Invalid("unregistered harness %q", kind)
		}
		public, err := p.Settings().Get(ctx, kind)
		if err != nil {
			return nil, err
		}
		if err := validate(public); err != nil {
			return nil, db.Invalid("saved settings for %s are invalid; update them in Settings > Connections", kind)
		}
		return public, nil
	}
	handle(remote.KindSetupSnapshot, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.SetupSnapshotRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		out := make(remote.SetupSnapshot, len(validators))
		for _, kind := range r.Kinds {
			if _, visited := out[kind]; visited {
				continue
			}
			public, err := settings(ctx, p, kind)
			if err != nil {
				return nil, err
			}
			id, identity, err := p.ActiveIdentity(ctx, kind)
			if err != nil {
				return nil, err
			}
			out[kind] = remote.SetupInputs{Settings: public, Connection: remote.ActiveIdentityResult{ID: id, Identity: identity}}
		}
		return out, nil
	})
	handle(remote.KindSettingsGet, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.KindRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		return settings(ctx, p, r.Kind)
	})
	handle(remote.KindSettingsSave, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.SettingsRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		validate := validators[r.Kind]
		if validate == nil {
			return nil, db.Invalid("no public settings schema for harness %q", r.Kind)
		}
		if err := validate(r.Patch); err != nil {
			return nil, db.Invalid("invalid settings for %s: %s", r.Kind, err)
		}
		return remote.Empty{}, p.Settings().Save(ctx, r.Kind, r.Patch)
	})
	handle(remote.KindStatusError, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.StatusErrorRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		if _, ok := validators[r.Kind]; !ok {
			return nil, db.Invalid("unregistered harness %q", r.Kind)
		}
		return remote.Empty{}, p.SetLastError(ctx, r.Kind, r.Message)
	})
	handle(remote.KindIdentityActive, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.KindRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		id, err := p.Active(ctx, r.Kind)
		return remote.IDResult{ID: id}, err
	})
	handle(remote.KindIdentityActiveIdentity, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.KindRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		id, identity, err := p.ActiveIdentity(ctx, r.Kind)
		return remote.ActiveIdentityResult{ID: id, Identity: identity}, err
	})
	handle(remote.KindIdentitySwitch, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.SwitchRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		if r.Revive != 0 {
			if err := own(ctx, p, r.Revive); err != nil {
				return nil, err
			}
		}
		sw, err := p.SwitchInstance(ctx, r.Kind, r.Identity, r.Label, r.Revive)
		if err != nil {
			return nil, err
		}
		if switched != nil && sw.Old != sw.New {
			switched(p.Machine(), sw)
		}
		return remote.SwitchOf(sw), nil
	})
	handle(remote.KindIdentityExists, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.ConnectionRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		exists, err := p.ConnectionExists(ctx, r.ID)
		return remote.ConnectionExistsResult{Exists: exists}, err
	})
	handle(remote.KindIdentityHeld, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.HeldRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		label, err := p.HeldElsewhere(ctx, r.Kind, r.Identity)
		return remote.HeldResult{Machine: label}, err
	})
	handle(remote.KindIdentitySet, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.IdentityRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		return remote.Empty{}, p.SetConnectionIdentity(ctx, r.ID, r.Identity, r.Label)
	})
	handle(remote.KindIdentityRetired, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.KindRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		ids, err := p.RetiredConnections(ctx, r.Kind)
		if ids == nil {
			ids = []int64{}
		}
		return remote.IDsResult{IDs: ids}, err
	})
	handle(remote.KindIdentityEvidence, func(ctx context.Context, p Ports, body json.RawMessage) (any, error) {
		var r remote.ConnectionRequest
		if err := decodeBody(body, &r); err != nil {
			return nil, err
		}
		bindings, observations, unknown, err := p.ConnectionEvidence(ctx, r.ID)
		if bindings == nil {
			bindings = []harness.WorkspaceEvidence{}
		}
		return remote.Evidence{Bindings: bindings, Observations: observations, Unknown: unknown}, err
	})
}

func own(ctx context.Context, p Ports, id int64) error {
	exists, err := p.ConnectionExists(ctx, id)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: connection %d is not on this machine", db.ErrNotFound, id)
	}
	return nil
}

func decodeBody(body json.RawMessage, v any) error {
	if err := json.Unmarshal(body, v); err != nil {
		return db.Invalid("malformed setup request: %s", err)
	}
	return nil
}
