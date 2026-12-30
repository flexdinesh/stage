// Package t3setup owns how this Stage server reaches its one T3 backend:
// the effective T3 URL (the saved setting, else the default), the browser
// URL and the admin token (Settings; never the environment),
// the environment binding, pairing (pasted code or auto-pair through the
// local t3 CLI) and the status the setup UI shows (docs/api.md "T3
// connection").
//
// Instances: each T3 environment is its own harness connection. Pairing
// stamps the active T3 connection with the environment it reached; pairing
// a different environment retires that connection (its tasks, sessions and
// bindings stay on it, read-only) and makes a new one active, or revives the
// retired connection of that environment. An environment another machine is
// connected to is refused. While paired, the URL may change only to an
// address serving the same environment; PairAt moves to another T3 in one
// step. Unpair (disconnect)
// forgets the token and the saved settings (URL, browser URL, admin token);
// the connection keeps its environment, so pairing it again resumes it.
package t3setup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/t3"
)

// StatusProbeTimeout bounds the probe refresh of a status read.
const StatusProbeTimeout = 3 * time.Second

// Options configure New.
type Options struct {
	Settings   harness.Settings
	Secrets    harness.Secrets
	Identity   harness.Identity
	Client     t3.Client
	Endpoint   Endpoint // the endpoint the client was built with (Resolve)
	AdminToken string   // the saved admin token the client was built with
	ClientName string   // OAuth client name, also used in the auto-pair label
	// Fake: Client is the in-memory fake (no auto-pair; any URL is it).
	Fake bool
	// OnPaired runs after every successful pairing (full sync now). Must
	// not block.
	OnPaired func()
	// OnSwitched runs when pairing moved T3 to another connection, or
	// created the machine's first one (the adapter must follow before
	// OnPaired). Must not block.
	OnSwitched func(harness.Switch)
	Logger     *slog.Logger
	// Local finds and runs the t3 CLI on the machine T3 runs on; nil is
	// LocalCLI.
	Local Local
	// ProbeURL probes a candidate URL; nil = t3.ProbeURL with a 3s client.
	ProbeURL func(ctx context.Context, base string) t3.Probe
}

// Service is the T3 setup of this server. Safe for concurrent use.
type Service struct {
	o   Options
	log *slog.Logger

	opMu sync.Mutex // serializes URL changes and pairings

	mu    sync.Mutex
	ep    Endpoint
	admin bool // an admin token is saved
}

// New builds the service around a client already configured for
// o.Endpoint.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Endpoint.URL == "" {
		o.Endpoint = Resolve(Settings{})
	}
	if o.Local == nil {
		o.Local = &LocalCLI{}
	}
	if o.ProbeURL == nil {
		hc := &http.Client{Timeout: StatusProbeTimeout}
		o.ProbeURL = func(ctx context.Context, base string) t3.Probe { return t3.ProbeURL(ctx, hc, base) }
	}
	return &Service{o: o, log: o.Logger.With("component", "t3setup"), ep: o.Endpoint, admin: o.AdminToken != ""}
}

// AdminTokenSet reports whether an admin token is saved.
func (s *Service) AdminTokenSet() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.admin
}

// Endpoint is the T3 address in use now.
func (s *Service) Endpoint() Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ep
}

// Status is the setup state (Connector.Status details).
type Status struct {
	Conn     t3.ConnectionStatus
	State    t3.State
	Endpoint Endpoint
	AutoPair AutoPair
}

// Status reports the setup state. refresh: refresh a stale probe first
// (bounded by StatusProbeTimeout); otherwise memory only.
func (s *Service) Status(ctx context.Context, refresh bool) Status {
	if refresh {
		s.opMu.Lock()
		defer s.opMu.Unlock()
		pctx, cancel := context.WithTimeout(ctx, StatusProbeTimeout)
		s.o.Client.Probe(pctx)
		cancel()
	}
	st := s.o.Client.Status(ctx)
	if refresh {
		s.bindLegacy(ctx, st)
	}
	return Status{Conn: st, State: st.State(), Endpoint: s.Endpoint(), AutoPair: s.autoPair(refresh)}
}

// SetURL saves the T3 URL setting (nil: back to the default) and points the
// client at it. 409 when the server is bound to a T3 environment the new
// URL does not serve; 400 for an invalid URL.
func (s *Service) SetURL(ctx context.Context, raw *string) error {
	target, source := DefaultT3URL, SourceDefault
	var saved *string
	if raw != nil {
		u, err := NormalizeURL(*raw)
		if err != nil {
			return contract.Invalid("%s", err.Error())
		}
		target, saved, source = u, &u, SourceSettings
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.checkBinding(ctx, target); err != nil {
		return err
	}
	return s.saveURL(ctx, target, saved, source)
}

// saveURL saves the T3 URL setting and points the client at target. opMu
// held.
func (s *Service) saveURL(ctx context.Context, target string, saved *string, source string) error {
	if err := saveSettings(ctx, s.o.Settings, map[string]*string{"url": saved}); err != nil {
		return err
	}
	s.mu.Lock()
	ep := s.ep
	ep.URL, ep.Source = target, source
	if !ep.PublicSet {
		ep.PublicURL = target
	}
	s.ep = ep
	s.mu.Unlock()
	s.o.Client.Reconfigure(ep.URL, ep.PublicURL)
	s.log.Info("t3 url set", "url", ep.URL, "source", ep.Source)
	return nil
}

// SetPublicURL saves the browser URL setting (nil: the T3 URL). 400 for an
// invalid URL.
func (s *Service) SetPublicURL(ctx context.Context, raw *string) error {
	var saved *string
	if raw != nil {
		u, err := NormalizeURL(*raw)
		if err != nil {
			return contract.Invalid("publicUrl: %s", err.Error())
		}
		saved = &u
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := saveSettings(ctx, s.o.Settings, map[string]*string{"publicUrl": saved}); err != nil {
		return err
	}
	s.mu.Lock()
	ep := s.ep
	ep.PublicURL, ep.PublicSet = ep.URL, saved != nil
	if saved != nil {
		ep.PublicURL = *saved
	}
	s.ep = ep
	s.mu.Unlock()
	s.o.Client.Reconfigure(ep.URL, ep.PublicURL)
	s.log.Info("t3 browser url set", "url", ep.PublicURL)
	return nil
}

// SetAdminToken saves the admin token ("" clears it) and hands it to the
// client, which obtains a token with it now when it has no valid one (502
// when that fails; the admin token stays saved, so renewal retries).
func (s *Service) SetAdminToken(ctx context.Context, tok string) error {
	tok = strings.TrimSpace(tok)
	if s.o.Secrets == nil {
		return errors.New("t3: no admin token store")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if tok != "" {
		if err := s.checkFree(ctx, s.o.Client.Probe(ctx)); err != nil {
			return err
		}
	}
	if err := s.saveAdminToken(ctx, tok); err != nil {
		return err
	}
	s.mu.Lock()
	s.admin = tok != ""
	s.mu.Unlock()
	if err := s.o.Client.SetAdminToken(ctx, tok); err != nil {
		return &contract.HarnessError{Err: errors.New("the admin token did not work: " + err.Error())}
	}
	if tok != "" {
		if _, err := s.afterToken(ctx); err != nil {
			return err
		}
	}
	s.log.Info("t3 admin token set", "set", tok != "")
	return nil
}

// Paired is the outcome of a pairing.
type Paired struct {
	// Replaced is the T3 connection this pairing retired (0 when the
	// same environment was paired again, or the old one held nothing).
	Replaced int64
}

// Pair redeems a pairing code (`t3 pair`), records the T3 environment it
// reached on the T3 connection, and kicks a sync. A different environment
// than the connection's replaces it (see the package doc). 502 when pairing
// fails.
func (s *Service) Pair(ctx context.Context, code string) (Paired, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p := s.o.Client.Probe(ctx)
	if err := s.checkFree(ctx, p); err != nil {
		return Paired{}, err
	}
	if err := s.o.Client.Pair(ctx, code); err != nil {
		return Paired{}, pairFailed(err, s.Endpoint().URL, p)
	}
	return s.afterToken(ctx)
}

// CodeReplacesConnection is PairAt's 409 for a T3 other than the paired one.
const CodeReplacesConnection = "replaces_connection"

// PairAt pairs with the T3 at raw in one step: it redeems code there, then
// saves the URL and uses the new token. When that replaces the paired T3
// (409 CodeReplacesConnection without replace), its token, admin token and
// browser URL are forgotten as Unpair does. Nothing changes, and the code
// stays valid, until the T3 there answered and may be used; nothing changes
// when it refuses the code.
func (s *Service) PairAt(ctx context.Context, raw, code string, replace bool) (Paired, error) {
	target, err := NormalizeURL(raw)
	if err != nil {
		return Paired{}, contract.Invalid("%s", err.Error())
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	st := s.o.Client.Status(ctx)
	s.bindLegacy(ctx, st)
	p := s.probe(ctx, target)
	if !p.Reachable || p.Identity == nil {
		return Paired{}, pairErr("no T3 server answered at %s (%s); start it, or check the URL, and try again", target, orNoAnswer(p.Err))
	}
	if err := s.checkFree(ctx, p); err != nil {
		return Paired{}, err
	}
	bound, label, err := s.bound(ctx)
	if err != nil {
		return Paired{}, err
	}
	switching := (st.HasToken || s.AdminTokenSet()) && bound != p.Identity.EnvironmentID
	if switching && !replace {
		if label == "" {
			label = s.Endpoint().URL
		}
		return Paired{}, &contract.ConflictError{Code: CodeReplacesConnection, Msg: fmt.Sprintf(
			"Replace T3 '%s' with '%s'? This machine uses one T3 at a time. The current one's tasks stay here, read-only, until you pair it again.", label, p.Identity.Name())}
	}
	tok, err := s.o.Client.Authorize(ctx, target, code)
	if err != nil {
		return Paired{}, pairFailed(err, target, p)
	}
	if switching {
		if err := s.unpair(ctx); err != nil {
			return Paired{}, err
		}
	}
	if target != s.Endpoint().URL {
		if err := s.saveURL(ctx, target, &target, SourceSettings); err != nil {
			return Paired{}, err
		}
	}
	// The connection moves before the token works, so nothing reads the new
	// T3 for the old connection.
	out, err := s.bind(ctx, p.Identity)
	if err != nil {
		return out, err
	}
	if err := s.o.Client.Adopt(ctx, tok); err != nil {
		return out, err
	}
	s.o.Client.Probe(ctx) // the reply's status shows the new T3
	if s.o.OnPaired != nil {
		s.o.OnPaired()
	}
	return out, nil
}

// checkFree refuses (409) a T3 that another machine is connected to: its
// projects and threads would show twice. Pairing the T3 this machine is
// already connected to again is not checked. opMu held.
func (s *Service) checkFree(ctx context.Context, p t3.Probe) error {
	if p.Identity == nil {
		return nil
	}
	env := p.Identity.EnvironmentID
	if s.o.Client.Status(ctx).HasToken || s.AdminTokenSet() {
		bound, _, err := s.bound(ctx)
		if err != nil || bound == env {
			return err
		}
	}
	machine, err := s.o.Identity.HeldElsewhere(ctx, t3.Kind, env)
	if err != nil || machine == "" {
		return err
	}
	return contract.Conflict("T3 '%s' is already connected on machine '%s'. Use that connection, or disconnect it there first.", p.Identity.Name(), machine)
}

// probe is what answers at target now.
func (s *Service) probe(ctx context.Context, target string) t3.Probe {
	if s.o.Fake {
		return s.o.Client.Probe(ctx) // the fake answers at every URL
	}
	return s.o.ProbeURL(ctx, target)
}

// pairFailed is a refused pairing code: always 502 (the chain is dropped so
// ErrNotConnected can't map to 503). A code works only on the T3 that made
// it, so it names the one asked.
func pairFailed(err error, url string, p t3.Probe) error {
	var oe *t3.OAuthError
	if errors.As(err, &oe) && oe.Step == "decision" {
		at := url
		if p.Identity != nil {
			at = fmt.Sprintf("'%s' at %s", p.Identity.Name(), url)
		}
		return pairErr("pairing failed: %s. The code must come from `t3 pair` on T3 %s", strings.TrimRight(err.Error(), "."), at)
	}
	return pairErr("pairing failed: %s", err.Error())
}

// afterToken records the T3 environment a new token reached on the T3
// connection (see Pair) and kicks a sync. opMu held.
func (s *Service) afterToken(ctx context.Context) (Paired, error) {
	var out Paired
	if p := s.o.Client.Probe(ctx); p.Identity != nil {
		var err error
		if out, err = s.bind(ctx, p.Identity); err != nil {
			return out, err
		}
	}
	if s.o.OnPaired != nil {
		s.o.OnPaired()
	}
	return out, nil
}

// bind makes id's environment the machine's active T3 connection. opMu held.
func (s *Service) bind(ctx context.Context, id *t3.Identity) (Paired, error) {
	var out Paired
	sw, err := s.o.Identity.SwitchInstance(ctx, t3.Kind, id.EnvironmentID, id.Label, 0)
	if err != nil {
		return out, err
	}
	switch {
	case sw.Changed:
		s.log.Info("t3 connection replaced", "from", sw.Old, "to", sw.New, "revived", sw.Revived, "environment", id.EnvironmentID)
		if s.o.OnSwitched != nil {
			s.o.OnSwitched(sw)
		}
		if exists, err := s.o.Identity.ConnectionExists(ctx, sw.Old); err == nil && exists {
			out.Replaced = sw.Old
		}
	case sw.Old == 0 && sw.New != 0:
		// The machine's first T3 connection (a remote machine has none
		// until its first pairing).
		s.log.Info("t3 connection created", "connection", sw.New, "environment", id.EnvironmentID)
		if s.o.OnSwitched != nil {
			s.o.OnSwitched(sw)
		}
	}
	return out, nil
}

// Unpair disconnects: forgets the admin token, the token and the saved URL
// and browser URL (back to the defaults). The T3 connection keeps its
// environment, so pairing it again resumes it and pairing another T3
// replaces it. Tasks, projects and the mirror stay. Nothing is sent to T3
// (the token stays valid there until it expires). Idempotent.
func (s *Service) Unpair(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	return s.unpair(ctx)
}

// unpair is Unpair with opMu held.
func (s *Service) unpair(ctx context.Context) error {
	if s.o.Secrets != nil {
		if err := s.saveAdminToken(ctx, ""); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.admin = false
	s.mu.Unlock()
	if err := s.o.Client.SetAdminToken(ctx, ""); err != nil {
		return err
	}
	if err := s.o.Client.Unpair(ctx); err != nil {
		return err
	}
	if err := saveSettings(ctx, s.o.Settings, map[string]*string{"url": nil, "publicUrl": nil}); err != nil {
		return err
	}
	ep := Resolve(Settings{})
	s.mu.Lock()
	s.ep = ep
	s.mu.Unlock()
	s.o.Client.Reconfigure(ep.URL, ep.PublicURL)
	s.log.Info("t3 disconnected")
	return nil
}

func (s *Service) saveAdminToken(ctx context.Context, tok string) error {
	if tok == "" {
		return s.o.Secrets.Delete(ctx, t3.Kind, adminTokenKey)
	}
	return saveSecret(ctx, s.o.Secrets, adminTokenKey, tok)
}

// bound is the active T3 connection's environment ("" when none yet) and
// its label (the probed T3's label when it is that environment, else the id).
func (s *Service) bound(ctx context.Context) (string, string, error) {
	_, env, err := s.o.Identity.ActiveIdentity(ctx, t3.Kind)
	if err != nil || env == "" {
		return "", "", err
	}
	label := env
	if p := s.o.Client.Status(ctx).Probe; p.Identity != nil && p.Identity.EnvironmentID == env && p.Identity.Label != "" {
		label = p.Identity.Label
	}
	return env, label, nil
}

// bindLegacy stamps a T3 connection paired before identities existed: it
// holds a valid token T3 has not rejected and the URL answers with an
// identity. It never replaces a stamped connection. opMu held.
func (s *Service) bindLegacy(ctx context.Context, st t3.ConnectionStatus) {
	if !st.Connected || st.Probe.Identity == nil {
		return
	}
	_, env, err := s.o.Identity.ActiveIdentity(ctx, t3.Kind)
	if err != nil || env != "" {
		return
	}
	sw, err := s.o.Identity.SwitchInstance(ctx, t3.Kind, st.Probe.Identity.EnvironmentID, st.Probe.Identity.Label, 0)
	if err != nil {
		s.log.Warn("stamp t3 environment", "err", err)
		return
	}
	if sw.Old == 0 && sw.New != 0 && s.o.OnSwitched != nil {
		s.o.OnSwitched(sw)
	}
}

// checkBinding allows target when not paired, or when it serves the paired
// environment. A different T3 is paired only after Disconnect, so the
// replacement is explicit. opMu held.
func (s *Service) checkBinding(ctx context.Context, target string) error {
	st := s.o.Client.Status(ctx)
	s.bindLegacy(ctx, st)
	if !st.HasToken {
		return nil
	}
	bound, label, err := s.bound(ctx)
	if err != nil || bound == "" {
		return err
	}
	p := s.probe(ctx, target)
	if !p.Reachable || p.Identity == nil {
		return contract.Conflict("This stage server is paired with T3 '%s'. No T3 answered at %s (%s), so it cannot be checked; start it and try again, or disconnect first.", label, target, orNoAnswer(p.Err))
	}
	if p.Identity.EnvironmentID != bound {
		return contract.Conflict("This stage server is paired with T3 '%s'. To use the T3 there instead, pair with its URL and a code from it, or disconnect first; the current T3's tasks stay here, read-only.", label)
	}
	return nil
}

// pairErr wraps a CLI failure as a 502.
func pairErr(format string, a ...any) error {
	return &contract.HarnessError{Err: fmt.Errorf(format, a...)}
}

// IsFake reports whether c is the in-memory fake (or wraps it).
func IsFake(c t3.Client) bool {
	_, ok := c.(interface{ SetProbe(t3.Probe) })
	return ok
}
