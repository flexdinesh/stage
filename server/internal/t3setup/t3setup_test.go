package t3setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine/storeports"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/t3setup"
)

var testDB dbtest.DB

// client is the fake with a switchable token and counted probes.
type client struct {
	*t3.Fake
	paired atomic.Bool // Status: a valid token
	probes atomic.Int32
	asked  []string
	refuse error
}

func (c *client) Status(ctx context.Context) t3.ConnectionStatus {
	st := c.Fake.Status(ctx)
	st.Connected, st.HasToken = c.paired.Load(), c.paired.Load()
	return st
}

func (c *client) Probe(ctx context.Context) t3.Probe {
	c.probes.Add(1)
	return c.Fake.Probe(ctx)
}

func (c *client) Pair(ctx context.Context, code string) error {
	if err := c.Fake.Pair(ctx, code); err != nil {
		return err
	}
	c.paired.Store(true)
	return nil
}

// Authorize records the URL asked; refuse is its failure.
func (c *client) Authorize(ctx context.Context, base, code string) (t3.StoredToken, error) {
	c.asked = append(c.asked, base)
	if c.refuse != nil {
		return t3.StoredToken{}, c.refuse
	}
	return c.Fake.Authorize(ctx, base, code)
}

func (c *client) Adopt(ctx context.Context, tok t3.StoredToken) error {
	if err := c.Fake.Adopt(ctx, tok); err != nil {
		return err
	}
	c.paired.Store(true)
	return nil
}

// SetAdminToken: a non-empty admin token mints a token at once.
func (c *client) SetAdminToken(ctx context.Context, token string) error {
	if err := c.Fake.SetAdminToken(ctx, token); err != nil {
		return err
	}
	if token != "" {
		c.paired.Store(true)
	}
	return nil
}

func (c *client) Unpair(ctx context.Context) error {
	if err := c.Fake.Unpair(ctx); err != nil {
		return err
	}
	c.paired.Store(false)
	return nil
}

func reachable(env string) t3.Probe {
	return t3.Probe{Reachable: true, CheckedAt: time.Now(), Identity: &t3.Identity{EnvironmentID: env, Label: "box " + env, ServerVersion: "0.1.9"}}
}

type env struct {
	t      *testing.T
	store  *db.Store
	ports  storeports.Ports
	client *client
	svc    *t3setup.Service
	// candidates: what ProbeURL answers per URL (absent: refused).
	candidates map[string]t3.Probe
	runs       [][]string
	runOut     []byte
	runErr     error
	paths      map[string]bool // executables LookPath finds
	kicks      atomic.Int32
	switches   []harness.Switch
	held       map[string]string
}

func newEnv(t *testing.T, bin string, fake bool) *env {
	t.Helper()
	return newEnvWith(t, bin, fake, nil)
}

// newEnvHeld: held is the machine connected to each environment.
func newEnvHeld(t *testing.T, held map[string]string) *env {
	t.Helper()
	return newEnvWith(t, "", false, held)
}

func newEnvWith(t *testing.T, bin string, fake bool, held map[string]string) *env {
	t.Helper()
	e := &env{
		held: held,
		t:    t, store: db.NewStore(testDB.Reset(t)), client: &client{Fake: t3.NewFake()},
		candidates: map[string]t3.Probe{}, paths: map[string]bool{},
	}
	e.client.SetProbe(reachable("env-a"))
	e.ports = storeports.New(e.store.OnMachine(db.LocalMachine), harness.MustRegistry(t3.Descriptor))
	e.ports.Held = func(_ context.Context, _ int64, _, identity string) (string, error) { return e.held[identity], nil }
	e.svc = t3setup.New(t3setup.Options{
		Settings: e.ports.Settings(), Secrets: e.ports.Secrets(), Identity: e.ports,
		Client: e.client, ClientName: "stage", Fake: fake,
		OnPaired:   func() { e.kicks.Add(1) },
		OnSwitched: func(sw harness.Switch) { e.switches = append(e.switches, sw) },
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Local: &t3setup.LocalCLI{
			Bin: bin,
			Exec: func(_ context.Context, bin string, args []string) ([]byte, error) {
				e.runs = append(e.runs, append([]string{bin}, args...))
				return e.runOut, e.runErr
			},
			LookPath: func(file string) (string, error) {
				if e.paths[file] {
					if !strings.Contains(file, "/") {
						return "/usr/bin/" + file, nil
					}
					return file, nil
				}
				return "", errors.New("not found")
			},
		},
		ProbeURL: func(_ context.Context, base string) t3.Probe {
			if p, ok := e.candidates[base]; ok {
				return p
			}
			return t3.Probe{CheckedAt: time.Now(), Err: "connection refused"}
		},
	})
	return e
}

func (e *env) bound() string {
	e.t.Helper()
	_, identity, err := e.ports.ActiveIdentity(e.t.Context(), t3.Kind)
	if err != nil {
		e.t.Fatal(err)
	}
	return identity
}

func (e *env) savedSettings() t3setup.Settings {
	e.t.Helper()
	raw, err := e.ports.Settings().Get(e.t.Context(), t3.Kind)
	if err != nil {
		e.t.Fatal(err)
	}
	var settings t3setup.Settings
	if err := json.Unmarshal(raw, &settings); err != nil {
		e.t.Fatal(err)
	}
	return settings
}

func (e *env) savedAdminToken() string {
	e.t.Helper()
	raw, err := e.ports.Secrets().Get(e.t.Context(), t3.Kind, "adminToken")
	if err != nil {
		e.t.Fatal(err)
	}
	if raw == nil {
		return ""
	}
	var token string
	if err := json.Unmarshal(raw, &token); err != nil {
		e.t.Fatal(err)
	}
	return token
}

func isConflict(err error, contains string) bool {
	var c *db.ConflictError
	return errors.As(err, &c) && strings.Contains(c.Msg, contains)
}

func TestResolve(t *testing.T) {
	saved, public, empty := "http://127.0.0.1:4000", "https://t3.example", ""
	for _, tc := range []struct {
		name string
		conn t3setup.Settings
		want t3setup.Endpoint
	}{
		{"default", t3setup.Settings{}, t3setup.Endpoint{URL: t3setup.DefaultT3URL, PublicURL: t3setup.DefaultT3URL, Source: "default"}},
		{"empty", t3setup.Settings{URL: &empty, PublicURL: &empty}, t3setup.Endpoint{URL: t3setup.DefaultT3URL, PublicURL: t3setup.DefaultT3URL, Source: "default"}},
		{"settings", t3setup.Settings{URL: &saved}, t3setup.Endpoint{URL: saved, PublicURL: saved, Source: "settings"}},
		{"browser URL", t3setup.Settings{URL: &saved, PublicURL: &public}, t3setup.Endpoint{URL: saved, PublicURL: public, Source: "settings", PublicSet: true}},
		{"browser URL, default T3 URL", t3setup.Settings{PublicURL: &public}, t3setup.Endpoint{URL: t3setup.DefaultT3URL, PublicURL: public, Source: "default", PublicSet: true}},
	} {
		if got := t3setup.Resolve(tc.conn); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		" http://127.0.0.1:3773/ ": "http://127.0.0.1:3773",
		"HTTPS://t3.example.com":   "https://t3.example.com",
		"http://[::1]:3773":        "http://[::1]:3773",
	} {
		if got, err := t3setup.NormalizeURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "127.0.0.1:3773", "ftp://h", "http://", "http://h/t3", "http://h?x=1", "http://u:p@h", "http://h#f", "localhost"} {
		if got, err := t3setup.NormalizeURL(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

func TestIsLoopbackURL(t *testing.T) {
	for u, want := range map[string]bool{
		"http://localhost:3773": true, "http://LOCALHOST": true, "http://127.0.0.1:3773": true, "http://127.8.9.10": true,
		"http://[::1]:3773": true, "http://192.168.1.5:3773": false, "http://t3.lan": false, "http://0.0.0.0:3773": false,
		"http://localhost.example.com": false,
	} {
		if got := t3setup.IsLoopbackURL(u); got != want {
			t.Errorf("%s: %v, want %v", u, got, want)
		}
	}
}

func TestAutoPairAvailability(t *testing.T) {
	ctx := context.Background()
	reason := func(e *env) (bool, string) {
		ap := e.svc.Status(ctx, false).AutoPair
		return ap.Available, ap.Reason
	}
	e := newEnv(t, "", true)
	e.paths["t3"] = true
	if ok, r := reason(e); ok || r != "fake" {
		t.Fatalf("fake: %v %q", ok, r)
	}

	e = newEnv(t, "", false)
	if err := e.svc.SetURL(ctx, ptr("http://192.168.1.5:3773")); err != nil {
		t.Fatal(err)
	}
	e.paths["t3"] = true
	if ok, r := reason(e); ok || r != "not_local" {
		t.Fatalf("remote: %v %q", ok, r)
	}

	e = newEnv(t, "", false)
	if ok, r := reason(e); ok || r != "cli_not_found" {
		t.Fatalf("no cli: %v %q", ok, r)
	}
	e.paths["t3"] = true
	if ok, r := reason(e); !ok || r != "" {
		t.Fatalf("t3 on PATH: %v %q", ok, r)
	}

	// T3_BIN is the only candidate when set.
	e = newEnv(t, "/opt/t3/t3", false)
	e.paths["t3"] = true
	if ok, r := reason(e); ok || r != "cli_not_found" {
		t.Fatalf("missing T3_BIN: %v %q", ok, r)
	}
	e.paths["/opt/t3/t3"] = true
	if ap := e.svc.Status(ctx, false).AutoPair; !ap.Available || ap.Bin != "/opt/t3/t3" {
		t.Fatalf("T3_BIN: %+v", ap)
	}
}

// rescanTools finds t3 at bin only after a Refresh (a CLI installed after
// the login-shell PATH was read).
type rescanTools struct {
	bin       string
	refreshed bool
}

func (r *rescanTools) LookPath(file string) (string, error) {
	if r.refreshed && file == "t3" {
		return r.bin, nil
	}
	return "", errors.New("not found")
}
func (r *rescanTools) PATH() string { return "" }
func (r *rescanTools) Refresh()     { r.refreshed = true }

func TestStatusRefreshRescansForCLI(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	tools := &rescanTools{bin: "/home/u/.local/bin/t3"}
	svc := t3setup.New(t3setup.Options{
		Settings: e.ports.Settings(), Secrets: e.ports.Secrets(), Identity: e.ports,
		Client: e.client, ClientName: "stage",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Local:  &t3setup.LocalCLI{Tools: tools},
	})
	if ap := svc.Status(ctx, false).AutoPair; ap.Available || ap.Reason != "cli_not_found" || tools.refreshed {
		t.Fatalf("memory status rescanned or found: %+v refreshed %v", ap, tools.refreshed)
	}
	if ap := svc.Status(ctx, true).AutoPair; !ap.Available || ap.Bin != tools.bin {
		t.Fatalf("refreshed status: %+v", ap)
	}
}

func TestAutoPairMintsAndRedeems(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	e.paths["t3"] = true
	e.runOut = []byte(`{"id":"p1","credential":"PAIR-123","label":"stage mcp","scopes":["orchestration:read"],"expiresAt":"2026-11-17T10:05:00Z"}` + "\n")
	if _, err := e.svc.AutoPair(ctx); err != nil {
		t.Fatal(err)
	}
	want := []string{"/usr/bin/t3", "auth", "pairing", "create", "--json", "--label", "stage mcp", "--ttl", "5m",
		"--scope", "orchestration:read", "--scope", "orchestration:operate", "--scope", "settings:write", "--scope", "source-control:write"}
	if len(e.runs) != 1 || !slices.Equal(e.runs[0], want) {
		t.Fatalf("ran %q", e.runs)
	}
	if !slices.Equal(e.client.Pairs, []string{"PAIR-123"}) || e.bound() != "env-a" || e.kicks.Load() != 1 {
		t.Fatalf("pairs %v bound %q kicks %d", e.client.Pairs, e.bound(), e.kicks.Load())
	}
	if st := e.svc.Status(ctx, true); st.State != t3.StateConnected {
		t.Fatalf("state %s", st.State)
	}
}

func TestAutoPairFailures(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	if _, err := e.svc.AutoPair(ctx); !isConflict(err, "t3 CLI, which was not found") || len(e.runs) != 0 {
		t.Fatalf("unavailable: %v", err)
	}
	e.paths["t3"] = true
	// T3 not answering: nothing is minted.
	e.client.SetProbe(t3.Probe{CheckedAt: time.Now(), Err: "connection refused"})
	if _, err := e.svc.AutoPair(ctx); err == nil || !strings.Contains(err.Error(), "no T3 server answered at http://127.0.0.1:3773 (connection refused)") || len(e.runs) != 0 {
		t.Fatalf("unreachable: %v, ran %q", err, e.runs)
	}
	e.client.SetProbe(reachable("env-a"))
	for _, tc := range []struct {
		out  string
		err  error
		want string
	}{
		{"", errors.New("exit status 1: no T3 home"), "t3 auth pairing create failed: exit status 1: no T3 home"},
		{"Pairing token issued", nil, "unexpected output: Pairing token issued"},
		{`{"id":"p1"}`, nil, "returned no credential"},
	} {
		e.runOut, e.runErr = []byte(tc.out), tc.err
		_, err := e.svc.AutoPair(ctx)
		var te *db.HarnessError
		if !errors.As(err, &te) || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%q/%v: %v", tc.out, tc.err, err)
		}
	}
	if len(e.client.Pairs) != 0 || e.bound() != "" || e.kicks.Load() != 0 {
		t.Fatalf("failed auto-pair paired: %v %q %d", e.client.Pairs, e.bound(), e.kicks.Load())
	}
}

// bind gives the active T3 connection a relation, so replacing its
// instance retires it instead of restamping it.
func (e *env) bind(workspace string) {
	e.t.Helper()
	_, err := e.store.InsertProject(context.Background(), db.Project{Title: workspace, Bindings: []db.ProjectBinding{{ConnectionID: e.store.ActiveID(db.LocalMachine, "t3"), ExternalProjectID: "p-" + workspace, Workspace: workspace}}})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestPairRecordsEnvironment(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	var te *db.HarnessError
	if _, err := e.svc.Pair(ctx, " "); !errors.As(err, &te) || !strings.Contains(err.Error(), "pairing failed: empty pairing code") {
		t.Fatalf("bad code: %v", err)
	}
	first := e.store.ActiveID(db.LocalMachine, "t3")
	paired, err := e.svc.Pair(ctx, "CODE-1")
	if err != nil || paired.Replaced != 0 {
		t.Fatalf("pair: %v %+v", err, paired)
	}
	if e.bound() != "env-a" || e.kicks.Load() != 1 || e.store.ActiveID(db.LocalMachine, "t3") != first || len(e.switches) != 0 {
		t.Fatalf("bound %q kicks %d id %d switches %v", e.bound(), e.kicks.Load(), e.store.ActiveID(db.LocalMachine, "t3"), e.switches)
	}
	// Same T3 again: same connection.
	if paired, err := e.svc.Pair(ctx, "CODE-2"); err != nil || paired.Replaced != 0 || e.bound() != "env-a" || e.store.ActiveID(db.LocalMachine, "t3") != first {
		t.Fatalf("re-pair: %v %+v %q", err, paired, e.bound())
	}
}

func TestPairingAnotherEnvironmentReplacesTheConnection(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	if _, err := e.svc.Pair(ctx, "CODE-1"); err != nil {
		t.Fatal(err)
	}
	first := e.store.ActiveID(db.LocalMachine, "t3")
	e.bind("/w/a")
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatal(err)
	}
	// Disconnect keeps the environment: the connection is unchanged.
	if e.bound() != "env-a" || e.store.ActiveID(db.LocalMachine, "t3") != first {
		t.Fatalf("unpair changed the connection: %q %d", e.bound(), e.store.ActiveID(db.LocalMachine, "t3"))
	}
	e.client.SetProbe(reachable("env-b"))
	paired, err := t3setup.NewConnector(e.svc).Run(ctx, t3.ActionPair, json.RawMessage(`{"code":"CODE-2"}`))
	if err != nil || paired.Message != "Paired with T3." {
		t.Fatal(paired, err)
	}
	second := e.store.ActiveID(db.LocalMachine, "t3")
	if second == first || e.bound() != "env-b" {
		t.Fatalf("not replaced: %d -> %d bound %q", first, second, e.bound())
	}
	if replaced, err := e.store.GetHarnessConnection(ctx, paired.Replaced); err != nil || paired.Replaced != first || replaced.Active || replaced.Label != "box env-a" || replaced.Bindings != 1 {
		t.Fatalf("replaced %+v, err %v", replaced, err)
	}
	if len(e.switches) != 1 || e.switches[0] != (harness.Switch{Old: first, New: second, Changed: true}) {
		t.Fatalf("switches %+v", e.switches)
	}
	// The old binding stays on the old connection; nothing is bound to env-b.
	p, err := e.store.ListProjects(ctx, "all")
	if err != nil || len(p) != 1 || len(p[0].Bindings) != 1 || p[0].Bindings[0].ConnectionID != first || p[0].Bindings[0].ConnectionActive {
		t.Fatalf("bindings %+v %v", p, err)
	}
	// env-a paired again: its connection comes back with its binding.
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatal(err)
	}
	e.client.SetProbe(reachable("env-a"))
	revived, err := e.svc.Pair(ctx, "CODE-3")
	if err != nil {
		t.Fatal(err)
	}
	if e.store.ActiveID(db.LocalMachine, "t3") != first || len(e.switches) != 2 || !e.switches[1].Revived {
		t.Fatalf("not revived: %d %+v", e.store.ActiveID(db.LocalMachine, "t3"), e.switches)
	}
	// env-b held nothing: deleted rather than kept as a replaced connection.
	if revived.Replaced != 0 {
		t.Fatalf("empty connection reported as replaced: %+v", revived.Replaced)
	}
	if p, _ := e.store.ListProjects(ctx, "all"); !p[0].Bindings[0].ConnectionActive {
		t.Fatal("revived binding still inactive")
	}
}

func TestPairingAnotherEnvironmentReplacesAnEmptyConnection(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	if _, err := e.svc.Pair(ctx, "CODE-1"); err != nil {
		t.Fatal(err)
	}
	first := e.store.ActiveID(db.LocalMachine, "t3")
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatal(err)
	}
	e.client.SetProbe(reachable("env-b"))
	paired, err := e.svc.Pair(ctx, "CODE-2")
	second := e.store.ActiveID(db.LocalMachine, "t3")
	if err != nil || paired.Replaced != 0 || e.bound() != "env-b" || second == 0 || second == first ||
		len(e.switches) != 1 || e.switches[0].Old != first || e.switches[0].New != second {
		t.Fatalf("replacement: %v %+v %q %d %v", err, paired, e.bound(), second, e.switches)
	}
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatalf("idempotent unpair: %v", err)
	}
}

// A saved admin token pairs T3 (it mints a token) and Disconnect forgets it
// with the token and the saved URLs, back to the defaults.
func TestAdminTokenAndDisconnect(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	conn := t3setup.NewConnector(e.svc)
	if conn.Summary(ctx).Configured {
		t.Fatal("a fresh T3 is configured")
	}
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:4000")); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetPublicURL(ctx, ptr("https://t3.example")); err != nil {
		t.Fatal(err)
	}
	if conn.Summary(ctx).Configured {
		t.Fatal("a saved URL alone made T3 configured")
	}
	if err := e.svc.SetAdminToken(ctx, " admin "); err != nil {
		t.Fatal(err)
	}
	if tok := e.savedAdminToken(); tok != "admin" || e.client.AdminToken != "admin" || !e.svc.AdminTokenSet() {
		t.Fatalf("admin token saved %q, client %q", tok, e.client.AdminToken)
	}
	if !conn.Summary(ctx).Configured || e.bound() != "env-a" || e.kicks.Load() != 1 {
		t.Fatalf("admin token did not pair: %+v bound %q kicks %d", conn.Summary(ctx), e.bound(), e.kicks.Load())
	}
	st, err := conn.Status(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range st.Fields {
		if f.ID == "adminToken" && (f.Value != "" || !f.Set) {
			t.Fatalf("admin token field %+v", f)
		}
	}
	if err := conn.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if conn.Summary(ctx).Configured || e.svc.AdminTokenSet() || e.client.AdminToken != "" {
		t.Fatalf("disconnected T3 still configured: %+v", conn.Summary(ctx))
	}
	if tok := e.savedAdminToken(); tok != "" {
		t.Fatalf("admin token kept %q", tok)
	}
	c := e.savedSettings()
	want := t3setup.Endpoint{URL: t3setup.DefaultT3URL, PublicURL: t3setup.DefaultT3URL, Source: "default"}
	if c.URL != nil || c.PublicURL != nil || e.svc.Endpoint() != want || e.client.BaseURL != want.URL || e.client.PublicURL != want.PublicURL {
		t.Fatalf("settings kept: %v %v %+v", c.URL, c.PublicURL, e.svc.Endpoint())
	}
	// The connection keeps its environment: pairing it again resumes it.
	if e.bound() != "env-a" {
		t.Fatalf("environment lost: %q", e.bound())
	}
}

func TestSetPublicURL(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	var inv *db.InvalidError
	if err := e.svc.SetPublicURL(ctx, ptr("http://h/path")); !errors.As(err, &inv) {
		t.Fatalf("invalid url: %v", err)
	}
	if err := e.svc.SetPublicURL(ctx, ptr("https://t3.example/")); err != nil {
		t.Fatal(err)
	}
	if ep := e.svc.Endpoint(); ep.PublicURL != "https://t3.example" || !ep.PublicSet || e.client.PublicURL != ep.PublicURL || ep.URL != t3setup.DefaultT3URL {
		t.Fatalf("endpoint %+v", ep)
	}
	st, err := t3setup.NewConnector(e.svc).Status(ctx, false)
	if err != nil || st.Phase != harness.PhaseNeedsSetup || st.Fix == nil || st.Fix.Command != "t3 pair" ||
		!slices.ContainsFunc(st.Facts, func(f execution.Fact) bool {
			return f.ID == "publicUrl" && f.Link == "https://t3.example"
		}) {
		t.Fatalf("unpaired status metadata: %+v, %v", st, err)
	}
	// A URL change keeps the saved browser URL.
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:4000")); err != nil {
		t.Fatal(err)
	}
	if ep := e.svc.Endpoint(); ep.PublicURL != "https://t3.example" || e.client.PublicURL != ep.PublicURL {
		t.Fatalf("browser URL lost: %+v", ep)
	}
	if c := e.savedSettings(); t3setup.Resolve(c) != e.svc.Endpoint() {
		t.Fatalf("restart resolves %+v, want %+v", t3setup.Resolve(c), e.svc.Endpoint())
	}
	// Cleared: it follows the T3 URL again.
	if err := e.svc.SetPublicURL(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if ep := e.svc.Endpoint(); ep.PublicURL != "http://127.0.0.1:4000" || ep.PublicSet || e.client.PublicURL != ep.PublicURL {
		t.Fatalf("cleared %+v", ep)
	}
}

func TestSetURL(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	var inv *db.InvalidError
	if err := e.svc.SetURL(ctx, ptr("http://h/path")); !errors.As(err, &inv) {
		t.Fatalf("invalid url: %v", err)
	}
	// Unbound: any valid URL, even one nothing answers at yet.
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:4000/")); err != nil {
		t.Fatal(err)
	}
	want := t3setup.Endpoint{URL: "http://127.0.0.1:4000", PublicURL: "http://127.0.0.1:4000", Source: "settings"}
	if ep := e.svc.Endpoint(); ep != want || e.client.BaseURL != want.URL || e.client.PublicURL != want.PublicURL {
		t.Fatalf("endpoint %+v, client %q %q", ep, e.client.BaseURL, e.client.PublicURL)
	}
	if c := e.savedSettings(); c.URL == nil || *c.URL != want.URL {
		t.Fatalf("saved %v", c.URL)
	}
	// A restart resolves the saved URL.
	if c := e.savedSettings(); t3setup.Resolve(c) != want {
		t.Fatal("saved URL not resolved at startup")
	}

	if _, err := e.svc.Pair(ctx, "CODE"); err != nil {
		t.Fatal(err)
	}
	// Bound to env-a: same environment elsewhere is fine.
	e.candidates["http://localhost:4001"] = reachable("env-a")
	if err := e.svc.SetURL(ctx, ptr("http://localhost:4001")); err != nil {
		t.Fatal(err)
	}
	// A different T3 is refused while paired, and nothing changes.
	e.candidates["http://127.0.0.1:5000"] = reachable("env-b")
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:5000")); !isConflict(err, "This stage server is paired with T3 'box env-a'. To use the T3 there instead, pair with its URL and a code from it, or disconnect first") {
		t.Fatalf("other env: %v", err)
	}
	// Nothing answering cannot be checked.
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:5001")); !isConflict(err, "No T3 answered at http://127.0.0.1:5001 (connection refused)") {
		t.Fatalf("unreachable: %v", err)
	}
	if ep := e.svc.Endpoint(); ep.URL != "http://localhost:4001" || e.client.BaseURL != ep.URL {
		t.Fatalf("refused change applied: %+v %q", ep, e.client.BaseURL)
	}
	// Reset: the default URL, if it serves the bound T3.
	e.candidates[t3setup.DefaultT3URL] = reachable("env-a")
	if err := e.svc.SetURL(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if ep := e.svc.Endpoint(); ep.URL != t3setup.DefaultT3URL || ep.Source != "default" || e.client.BaseURL != t3setup.DefaultT3URL {
		t.Fatalf("reset %+v", ep)
	}
	if c := e.savedSettings(); c.URL != nil {
		t.Fatalf("reset kept %q", *c.URL)
	}
	// Disconnected: the URL may point at another T3 (pairing it replaces).
	if err := e.svc.Unpair(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:5000")); err != nil {
		t.Fatalf("disconnected switch: %v", err)
	}
}

func TestLegacyPairingIsBound(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	e.client.paired.Store(true) // paired before binding existed
	e.candidates["http://127.0.0.1:5000"] = reachable("env-b")
	if err := e.svc.SetURL(ctx, ptr("http://127.0.0.1:5000")); !isConflict(err, "paired with T3 'box env-a'") {
		t.Fatalf("legacy switch: %v", err)
	}
	if e.bound() != "env-a" {
		t.Fatalf("bound %q", e.bound())
	}
}

func TestStatusRefreshesOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, "", false)
	e.svc.Status(ctx, false)
	if n := e.client.probes.Load(); n != 0 {
		t.Fatalf("memory-only status probed %d times", n)
	}
	st := e.svc.Status(ctx, true)
	if n := e.client.probes.Load(); n != 1 {
		t.Fatalf("refresh probed %d times", n)
	}
	if st.State != t3.StateUnpaired || st.Endpoint.Source != "default" {
		t.Fatalf("status %+v", st)
	}
	e.client.SetProbe(t3.Probe{Err: "connection refused"})
	if st := e.svc.Status(ctx, true); st.State != t3.StateUnreachable || st.Conn.Probe.Err != "connection refused" {
		t.Fatalf("unreachable %+v", st)
	}
}

func TestExecRunnerReportsStderr(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no /bin/sh")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "t3")
	script := "#!/bin/sh\nif [ \"$1\" = ok ]; then echo '{\"credential\":\"C\"}'; else echo 'boom' >&2; exit 3; fi\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cli := &t3setup.LocalCLI{}
	out, err := cli.Run(context.Background(), bin, []string{"ok"})
	if err != nil || strings.TrimSpace(string(out)) != `{"credential":"C"}` {
		t.Fatalf("ok: %q %v", out, err)
	}
	if _, err := cli.Run(context.Background(), bin, []string{"fail"}); err == nil || !strings.Contains(err.Error(), "exit status 3: boom") {
		t.Fatalf("fail: %v", err)
	}
}

func ptr(s string) *string { return &s }

// PairAt moves the machine to a T3 elsewhere in one step, and changes
// nothing until that T3 accepted the code.
func TestPairAtMovesToAnotherT3(t *testing.T) {
	const remote = "http://devbox:3773"
	ctx := t.Context()
	var conflict *db.ConflictError
	paired := func(t *testing.T) *env {
		e := newEnv(t, "", false)
		if _, err := e.svc.Pair(ctx, "A"); err != nil {
			t.Fatal(err)
		}
		e.bind("/w/a") // the connection holds work, so replacing it keeps it
		if err := e.svc.SetPublicURL(ctx, ptr("http://a.public")); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.SetAdminToken(ctx, "admin-a"); err != nil {
			t.Fatal(err)
		}
		e.candidates[remote] = reachable("env-b")
		return e
	}
	unchanged := func(t *testing.T, e *env) {
		t.Helper()
		if e.bound() != "env-a" || e.svc.Endpoint().URL != t3setup.DefaultT3URL || !e.client.Status(ctx).Connected || e.savedAdminToken() != "admin-a" {
			t.Fatalf("changed: bound %s, endpoint %+v, admin %q", e.bound(), e.svc.Endpoint(), e.savedAdminToken())
		}
	}

	t.Run("asks before replacing, with the code unspent", func(t *testing.T) {
		e := paired(t)
		_, err := e.svc.PairAt(ctx, remote, "B", false)
		if !errors.As(err, &conflict) || conflict.Code != t3setup.CodeReplacesConnection || !strings.Contains(conflict.Msg, "Replace T3 'box env-a' with 'box env-b'?") || len(e.client.asked) != 0 {
			t.Fatalf("%v (asked %v)", err, e.client.asked)
		}
		unchanged(t, e)
	})
	t.Run("replaces", func(t *testing.T) {
		e := paired(t)
		old := e.store.ActiveID(db.LocalMachine, t3.Kind)
		probes := e.client.probes.Load()
		out, err := e.svc.PairAt(ctx, remote+"/", "B", true)
		if err != nil || out.Replaced != old || e.bound() != "env-b" {
			t.Fatalf("%+v %v, bound %s", out, err, e.bound())
		}
		if e.client.probes.Load() == probes {
			t.Fatal("the new T3 was not probed for the reply's status")
		}
		// Nothing of the old T3 is used with the new one.
		want := t3setup.Endpoint{URL: remote, PublicURL: remote, Source: "settings"}
		if e.svc.Endpoint() != want || e.client.BaseURL != remote || e.savedAdminToken() != "" || !e.client.Status(ctx).Connected {
			t.Fatalf("endpoint %+v, client %q, admin %q", e.svc.Endpoint(), e.client.BaseURL, e.savedAdminToken())
		}
	})
	t.Run("a refused code changes nothing and names the T3", func(t *testing.T) {
		e := paired(t)
		e.client.refuse = &t3.OAuthError{Step: "decision", Status: 400, Message: "The pairing code is unknown."}
		_, err := e.svc.PairAt(ctx, remote, "WRONG", true)
		var he *db.HarnessError
		if !errors.As(err, &he) || !strings.Contains(err.Error(), "The code must come from `t3 pair` on T3 'box env-b' at "+remote) {
			t.Fatal(err)
		}
		unchanged(t, e)
	})
	t.Run("nothing answers", func(t *testing.T) {
		e := paired(t)
		if _, err := e.svc.PairAt(ctx, "http://devbox:1", "B", true); err == nil || !strings.Contains(err.Error(), "no T3 server answered at http://devbox:1 (connection refused)") {
			t.Fatal(err)
		}
		unchanged(t, e)
	})
	t.Run("another address of the same T3 keeps its settings", func(t *testing.T) {
		e := paired(t)
		e.candidates[remote] = reachable("env-a")
		old := e.store.ActiveID(db.LocalMachine, t3.Kind)
		if out, err := e.svc.PairAt(ctx, remote, "A2", false); err != nil || out.Replaced != 0 {
			t.Fatal(out, err)
		}
		if ep := e.svc.Endpoint(); ep.URL != remote || ep.PublicURL != "http://a.public" || e.savedAdminToken() != "admin-a" || e.store.ActiveID(db.LocalMachine, t3.Kind) != old {
			t.Fatalf("endpoint %+v, admin %q", ep, e.savedAdminToken())
		}
	})
}

// One T3 is connected through one machine: pairing it from another is
// refused before the code is spent, except to renew what is paired here.
func TestPairingAT3ConnectedElsewhereIsRefused(t *testing.T) {
	ctx := t.Context()
	e := newEnvHeld(t, map[string]string{"env-a": "devbox"})
	const want = "T3 'box env-a' is already connected on machine 'devbox'. Use that connection, or disconnect it there first."
	if _, err := e.svc.Pair(ctx, "A"); !isConflict(err, want) || len(e.client.Pairs) != 0 {
		t.Fatalf("pair: %v (%v)", err, e.client.Pairs)
	}
	e.candidates["http://devbox:3773"] = reachable("env-a")
	if _, err := e.svc.PairAt(ctx, "http://devbox:3773", "A", true); !isConflict(err, want) || len(e.client.asked) != 0 {
		t.Fatalf("pair at: %v", err)
	}
	if err := e.svc.SetAdminToken(ctx, "admin"); !isConflict(err, want) || e.savedAdminToken() != "" {
		t.Fatalf("admin token: %v", err)
	}
	if e.bound() != "" {
		t.Fatalf("bound %s", e.bound())
	}
	// Already duplicated before this check: renewing the pairing still works.
	e.held["env-a"] = ""
	if _, err := e.svc.Pair(ctx, "A"); err != nil {
		t.Fatal(err)
	}
	e.held["env-a"] = "devbox"
	if _, err := e.svc.Pair(ctx, "A2"); err != nil {
		t.Fatalf("renew: %v", err)
	}
}
