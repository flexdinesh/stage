package worker

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

func (w *runner) verified(res *http.Response) bool {
	return res.TLS != nil && res.TLS.HandshakeComplete && len(res.TLS.VerifiedChains) > 0 && res.Request != nil &&
		res.Request.URL.Scheme == "https" && "https://"+res.Request.URL.Host == w.cfg.URL &&
		len(res.TLS.PeerCertificates) > 0 && res.TLS.PeerCertificates[0].VerifyHostname(res.Request.URL.Hostname()) == nil
}

func (w *runner) enableConsumer(local *machine.Local) bool {
	raw := w.o.Consumer
	p, err := program.RemotePolicy(raw, w.cfg.URL)
	if err != nil || w.o.Harnesses == nil || p.Machine != w.cfg.MachineID || local.ID() != p.Machine || p.Registration != workerchan.Registration(w.cfg.Token) {
		return false
	}
	pin, err := program.Open(local, p.Policy)
	if err != nil {
		return false
	}
	// Never follow a redirect, including at channel establishment.
	client := *w.api.http
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	w.api.http = &client
	target := program.ID(raw)
	probe := func(ctx context.Context, env workerchan.Envelope, in program.Probe) machine.ProposalPin {
		session := w.cur.Load()
		if session == nil || session.id != in.Channel || session.ctx.Err() != nil || in.Target != target || in.Session.ConnectionID != env.ConnectionID || !pin.Current() {
			return machine.ProposalPin{}
		}
		source, ok := local.Probe(ctx, in.Session, w.o.Harnesses, in.Kind)
		if !ok {
			return machine.ProposalPin{}
		}
		return source
	}
	w.handlers[program.ProbeKind] = func(ctx context.Context, env workerchan.Envelope, _ workerchan.Upcall) (any, error) {
		var in program.Probe
		if json.Unmarshal(env.Body, &in) != nil {
			return nil, nil
		}
		return probe(ctx, env, in), nil
	}
	w.handlers[program.UseKind] = func(ctx context.Context, env workerchan.Envelope, _ workerchan.Upcall) (out any, err error) {
		defer func() {
			if recover() != nil {
				out, err = "unknown", nil
			}
		}()
		var use program.Use
		if json.Unmarshal(env.Body, &use) != nil || use.Execution == "" || use.Revision == "" || use.Task <= 0 || use.Attempt <= 0 || use.Source == (machine.ProposalPin{}) || probe(ctx, env, use.Probe) != use.Source || !pin.Verify() {
			return "unknown", nil
		}
		line := w.accept(ctx, env.ID, use)
		defer clear(line)
		if line == nil || ctx.Err() != nil || probe(ctx, env, use.Probe) != use.Source {
			return "unknown", nil
		}
		return pin.Run(ctx, bytes.NewReader(line)), nil
	}
	return true
}

// Generate a fresh recipient per invocation. A duplicated call has no key
// for the original reply. No diagnostics or raw response enter channel errors.
func (w *runner) accept(ctx context.Context, call string, use program.Use) []byte {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	priv, err := hpke.NewDHKEMPrivateKey(key)
	if err != nil {
		return nil
	}
	req, err := w.api.request(ctx, http.MethodPost, program.UsePath, program.Accept{Call: call, Execution: use.Execution, Key: key.PublicKey().Bytes()})
	if err != nil {
		return nil
	}
	req.GetBody = nil
	req.Header.Set(workerchan.SessionHeader, use.Channel)
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set("Accept-Encoding", "identity")
	res, err := w.api.http.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !w.verified(res) || res.Header.Get("Content-Type") != "application/octet-stream" || res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	sealed, err := io.ReadAll(io.LimitReader(res.Body, 8193))
	if err != nil || len(sealed) > 8192 || ctx.Err() != nil {
		return nil
	}
	line, err := hpke.Open(priv, hpke.HKDFSHA256(), hpke.AES256GCM(), use.Info(), sealed)
	if err != nil || len(line) < 2 || len(line) > 4097 || line[len(line)-1] != '\n' || !utf8.Valid(line) || bytes.ContainsAny(line[:len(line)-1], "\x00\r\n") {
		clear(line)
		return nil
	}
	return line
}
