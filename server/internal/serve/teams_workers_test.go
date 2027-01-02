package serve_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/sqlite"
	"github.com/flexdinesh/stage/server/internal/db/sqlite/sqlitetest"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/t3"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// teamWorker is one team's worker on the shared host, simulating its own
// OS account: its own HOME, runtime dir (gateway socket), data dir and
// worker dir.
type teamWorker struct {
	cfgPath string
	env     map[string]string
	machine int64
	cancel  context.CancelFunc
	done    chan error
	online  chan struct{}
}

func newTeamWorker(t *testing.T, short, name string) *teamWorker {
	t.Helper()
	root := filepath.Join(short, name)
	for _, d := range []string{"home", "rt", "data"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &teamWorker{
		cfgPath: filepath.Join(root, "data", "worker", worker.ConfigFile),
		env: map[string]string{"HOME": filepath.Join(root, "home"), "XDG_RUNTIME_DIR": filepath.Join(root, "rt"),
			"STAGE_DATA_DIR": filepath.Join(root, "data")},
	}
}

func (w *teamWorker) getenv(k string) string { return w.env[k] }

func (w *teamWorker) start(t *testing.T, h *http.Client) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	w.cancel, w.done, w.online = cancel, make(chan error, 1), make(chan struct{}, 1)
	go func() {
		w.done <- worker.Run(ctx, worker.RunOptions{ConfigPath: w.cfgPath, Logger: quiet(), HTTP: h, Getenv: w.getenv,
			MinBackoff: 20 * time.Millisecond, MaxBackoff: 100 * time.Millisecond,
			OnState: func(s worker.State) {
				if s.State == worker.StateOnline {
					select {
					case w.online <- struct{}{}:
					default:
					}
				}
			}})
	}()
	select {
	case <-w.online:
	case err := <-w.done:
		t.Fatalf("worker %s exited: %v", w.cfgPath, err)
	case <-time.After(testStartupTimeout):
		t.Fatalf("worker %s not online", w.cfgPath)
	}
}

func (w *teamWorker) stop(t *testing.T) error {
	t.Helper()
	w.cancel()
	select {
	case err := <-w.done:
		return err
	case <-time.After(30 * time.Second):
		t.Fatal("worker did not stop")
		return nil
	}
}

// One host serves two teams through two workers under separate runtime
// identities: separate registrations with the same host identity, own
// credentials, independent restarts, and removing one leaves the other
// online with its own token and credentials.
func TestTeamsTwoWorkersOnOneHost(t *testing.T) {
	short := isolate(t)
	upstream := freePort(t)
	proxy := proxyFor(t, upstream)
	origin := proxy.URL
	// Start on a migrated database: on a busy machine, running every
	// migration can outlast the wait for the server.
	tmpl, err := sqlitetest.Template()
	if err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(short, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, sqlite.DBFile), tmpl, 0o600); err != nil {
		t.Fatal(err)
	}
	c := cfg(t, dataDir, upstream, "unix:"+filepath.Join(short, "product.sock"))
	c.PublicURL = origin
	c.MultiUser = new(true)
	output := &syncBuffer{}
	startSharedOwner(t, serve.Options{Config: c, BootstrapOutput: output, HarnessOverrides: map[string]any{t3.Kind: newT3()}})
	owner, ada := browserClient(t, proxy), browserClient(t, proxy)
	claimBrowser(t, owner, origin, output.String())
	send := func(h *http.Client, method, path string, headers http.Header, body string, want int, out any) {
		t.Helper()
		req := transportRequest{method: method, path: path, headers: headers, body: body}
		if method != "GET" {
			req.origin = origin
		}
		req.send(t, h, origin, want, out)
	}
	var mine []struct{ ID int64 }
	send(owner, "GET", "/api/teams", nil, "", 200, &mine)
	def := mine[0].ID
	var red struct{ ID int64 }
	send(owner, "POST", "/api/admin/teams", nil, `{"name":"Red"}`, 201, &red)
	var invite struct{ URL string }
	send(owner, "POST", fmt.Sprintf("/api/admin/teams/%d/first-admin-invitations", red.ID), nil, `{"email":"ada@example.test"}`, 201, &invite)
	send(ada, "POST", "/api/auth/invite", nil, fmt.Sprintf(`{"token":%q,"name":"Ada","password":"starfish collides tonight"}`, linkToken(t, invite.URL)), 200, nil)

	pair := func(h *http.Client, team int64) string {
		var p struct{ Link string }
		send(h, "POST", "/api/machines/pairings", teamHeader(team), `{}`, 201, &p)
		return p.Link
	}
	machines := func(h *http.Client, team int64) map[int64]string {
		var list struct {
			Machines []struct {
				ID     int64
				Status string
			}
		}
		send(h, "GET", "/api/machines", teamHeader(team), "", 200, &list)
		out := map[int64]string{}
		for _, m := range list.Machines {
			out[m.ID] = m.Status
		}
		return out
	}

	// Both workers present the same host identity (--id) from separate
	// runtime identities.
	hostID := func() string { return "shared-host-machine-id" }
	blue, redW := newTeamWorker(t, short, "acct-default"), newTeamWorker(t, short, "acct-red")
	ctx := t.Context()
	for _, j := range []struct {
		w    *teamWorker
		link string
	}{{blue, pair(owner, def)}, {redW, pair(ada, red.ID)}} {
		r, err := worker.JoinMachine(ctx, worker.JoinOptions{Link: j.link, ConfigPath: j.w.cfgPath, ID: "laptop-1", Label: "laptop", HTTP: proxy.Client(), HostID: hostID})
		if err != nil || r.Restored {
			t.Fatalf("join %s: %+v %v", j.w.cfgPath, r, err)
		}
		j.w.machine = r.MachineID
	}
	if blue.machine == redW.machine {
		t.Fatalf("both teams share machine %d", blue.machine)
	}
	// Different credentials for one kind, private to each worker dir.
	for w, secret := range map[*teamWorker]string{blue: `"default-secret"`, redW: `"red-secret"`} {
		if err := worker.NewCredentialStore(w.cfgPath).Set(ctx, t3.Kind, "token", json.RawMessage(secret)); err != nil {
			t.Fatal(err)
		}
	}
	blue.start(t, proxy.Client())
	redW.start(t, proxy.Client())
	if got := machines(owner, def); got[blue.machine] != "online" || got[redW.machine] != "" {
		t.Fatalf("default team machines = %v", got)
	}
	if got := machines(ada, red.ID); got[redW.machine] != "online" || got[blue.machine] != "" {
		t.Fatalf("red machines = %v", got)
	}

	// Restart both: each comes back as its own registration.
	for _, w := range []*teamWorker{blue, redW} {
		if err := w.stop(t); err != nil {
			t.Fatalf("stop: %v", err)
		}
		w.start(t, proxy.Client())
	}

	// Red removes its registration: only the Red worker is revoked.
	send(owner, "DELETE", fmt.Sprintf("/api/machines/%d", redW.machine), teamHeader(def), "", 404, nil)
	send(ada, "DELETE", fmt.Sprintf("/api/machines/%d", redW.machine), teamHeader(red.ID), "", 204, nil)
	select {
	case err := <-redW.done:
		if !errors.Is(err, worker.ErrRevoked) {
			t.Fatalf("red worker after removal: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("red worker kept running after removal")
	}
	select {
	case err := <-blue.done:
		t.Fatalf("default worker exited after red removal: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if got := machines(owner, def); got[blue.machine] != "online" {
		t.Fatalf("default team machine after red removal = %v", got)
	}
	got, err := worker.NewCredentialStore(blue.cfgPath).Get(ctx, t3.Kind, "token")
	if err != nil || string(got) != `"default-secret"` {
		t.Fatalf("default worker credentials = %s, %v", got, err)
	}
	if err := blue.stop(t); err != nil {
		t.Fatalf("stop default worker: %v", err)
	}
}
