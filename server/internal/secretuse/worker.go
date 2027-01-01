package secretuse

import (
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/json"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

type workerProvider struct {
	program.WorkerPolicy
	target string
	hub    *workerchan.Hub
}

// EnableWorker configures one registration before the server starts serving.
func (s *Service) EnableWorker(hub *workerchan.Hub, origin, raw string) error {
	policy, err := program.RemotePolicy(raw, origin)
	if err != nil || hub == nil || s.access == nil {
		return ErrUnavailable
	}
	s.worker = &workerProvider{policy, program.ID(raw), hub}
	return nil
}

func (a Session) workerTarget(ctx context.Context) (boundTarget, string) {
	w, r := a.s.worker, a.run
	if w == nil || r.Personal || r.MachineID != w.Machine || r.Registration == "" || r.ProjectID != w.Project || r.Owner.TeamID != w.Team || r.Owner.InitiatorUserID != w.Account {
		return boundTarget{}, "secret_unavailable"
	}
	ready, channel := w.hub.Advertisement(w.Machine)
	if ready == nil || !slices.Contains(ready.ChannelKinds, program.UseKind) || !w.hub.Registered(w.Machine, channel, w.Registration) {
		return boundTarget{}, "secret_unavailable"
	}
	probe := program.Probe{Target: w.target, Channel: channel, Kind: a.s.store.Harness(r.Session.ConnectionID), Session: r.Session}
	raw, err := w.hub.CallAttached(ctx, w.Machine, channel, program.ProbeKind, r.Session.ConnectionID, probe, 3*time.Second, nil)
	var source machine.ProposalPin
	if err != nil || json.Unmarshal(raw, &source) != nil || source == (machine.ProposalPin{}) || !w.hub.Attached(w.Machine, channel) {
		return boundTarget{}, "secret_session_unavailable"
	}
	return boundTarget{HostTarget: HostTarget{ID: w.target, Command: w.Command}, source: source, worker: probe}, ""
}

// Only public metadata enters the RPC. Spend the receiver permit in the
// owner's context when the matching worker is ready, just before sealing.
func (a Session) dispatchWorker(ctx context.Context, e hostEntry, line []byte, live func(context.Context) bool) State {
	w := a.s.worker
	use := program.Use{Probe: e.worker, Source: e.source, Task: e.run.TaskID, Attempt: e.run.Attempt, Revision: e.row.Revision.String(), Execution: e.row.ExecutionID.String()}
	var sent bool
	seal := func(post context.Context, tokenID int64, execution string, key []byte) (out []byte) {
		defer func() {
			if recover() != nil {
				out = nil
			}
		}()
		if execution != use.Execution {
			return nil
		}
		pub, err := ecdh.X25519().NewPublicKey(key)
		if err != nil {
			return nil
		}
		pk, err := hpke.NewDHKEMPublicKey(pub)
		if err != nil {
			return nil
		}
		owner, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(post, cancel)
		defer stop()
		if !a.stillCurrent(owner, e) || !live(owner) || post.Err() != nil {
			return nil
		}
		ok, err := a.receipts.ReceiveWorker(owner, e.row.Ref, e.row.Revision, e.row.ExecutionID, tokenID)
		if !ok || err != nil || owner.Err() != nil || a.s.ctx.Err() != nil || !w.hub.Attached(w.Machine, use.Channel) {
			return nil
		}
		sealed, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.AES256GCM(), use.Info(), line)
		if err != nil || owner.Err() != nil || post.Err() != nil {
			return nil
		}
		sent = true
		return sealed
	}
	raw, err := w.hub.CallAttached(ctx, w.Machine, use.Channel, program.UseKind, e.run.Session.ConnectionID, use, time.Minute, seal)
	var state State
	if err != nil || !sent || ctx.Err() != nil || !w.hub.Attached(w.Machine, use.Channel) || json.Unmarshal(raw, &state) != nil || state != Succeeded && state != Failed {
		return Unknown
	}
	return state
}
