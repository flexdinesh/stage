package workerchan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// PrivateReply accepts only the worker's fresh public key and returns a
// sealed response. Never route this callback through Deliver or Envelope.
type PrivateReply func(ctx context.Context, tokenID int64, execution string, key []byte) []byte

// CallAttached never retargets an in-flight review across a reconnect.
func (h *Hub) CallAttached(ctx context.Context, machineID int64, attachment, kind string, connectionID int64, body any, timeout time.Duration, private PrivateReply) (json.RawMessage, error) {
	if attachment == "" || ctx.Err() != nil {
		return nil, ErrOffline
	}
	return h.call(ctx, machineID, kind, connectionID, body, timeout, nil, "", "", attachment, private)
}

// AcceptPrivate is only for the separately authenticated worker POST.
// Detach the callback before invoking it. The caller waits for its return
// before releasing or wiping any state the callback references.
func (h *Hub) AcceptPrivate(ctx context.Context, machineID int64, session, call, registration string, tokenID int64, execution string, key []byte) []byte {
	s := h.current(machineID, session)
	if s == nil || s.registration != registration {
		return nil
	}
	s.mu.Lock()
	p := s.pending[call]
	if p == nil || p.private == nil {
		s.mu.Unlock()
		return nil
	}
	reply := p.private
	p.private = nil
	p.running.Add(1)
	s.mu.Unlock()
	defer p.running.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	detach := context.AfterFunc(s.ctx, cancel)
	defer detach()
	if !s.alive() || p.ctx.Err() != nil || ctx.Err() != nil {
		return nil
	}
	return reply(ctx, tokenID, execution, key)
}

func Registration(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (h *Hub) Registered(machineID int64, session, registration string) bool {
	s := h.current(machineID, session)
	return s != nil && registration != "" && s.registration == registration
}
