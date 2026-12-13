package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// fakeIdentity records what the shell shows; fetch answers "<id>@<n>" or
// fetchErr, after hold (when set) returns.
type fakeIdentity struct {
	mu       sync.Mutex
	active   atomic.Pointer[target.Target]
	fetches  int
	fetchErr error
	iconErr  error
	hold     func()
	icons    []string
	titles   []string
	logs     []string
}

func newFakeIdentity(t target.Target) (*fakeIdentity, *identityShell) {
	f := &fakeIdentity{}
	f.active.Store(&t)
	return f, &identityShell{
		target: func() target.Target { return *f.active.Load() },
		fetch: func(_ context.Context, t target.Target) ([]byte, error) {
			f.mu.Lock()
			f.fetches++
			n, err, hold := f.fetches, f.fetchErr, f.hold
			f.mu.Unlock()
			if hold != nil {
				hold()
			}
			if err != nil {
				return nil, err
			}
			return fmt.Appendf(nil, "%s@%d", t.ID, n), nil
		},
		setIcon: func(png []byte) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.iconErr != nil {
				return f.iconErr
			}
			f.icons = append(f.icons, string(png))
			return nil
		},
		setTitle: func(title string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.titles = append(f.titles, title)
		},
		logf: func(format string, args ...any) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.logs = append(f.logs, fmt.Sprintf(format, args...))
		},
	}
}

func (f *fakeIdentity) state() (fetches int, icons, titles []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fetches, append([]string(nil), f.icons...), append([]string(nil), f.titles...)
}

func (f *fakeIdentity) switchTo(t target.Target) { f.active.Store(&t) }

func eq(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

var (
	localT  = target.Local("/run/stage.sock")
	remoteT = target.Target{ID: "r1", Name: "Studio", Kind: target.KindRemote, URL: "http://studio.lan:7380"}
)

func TestAppIdentitySkipsUnchangedIcon(t *testing.T) {
	ctx := context.Background()
	f, s := newFakeIdentity(localT)
	s.set(ctx, "v1", "stage")
	s.set(ctx, "v1", "stage")
	if n, icons, titles := f.state(); n != 1 || !eq(icons, []string{"local@1"}) || !eq(titles, []string{"stage", "stage"}) {
		t.Fatalf("same version: fetches %d, icons %q, titles %q", n, icons, titles)
	}
	s.set(ctx, "v2", "stage · studio")
	if n, icons, titles := f.state(); n != 2 || !eq(icons, []string{"local@1", "local@2"}) || titles[2] != "stage · studio" {
		t.Fatalf("new version: fetches %d, icons %q, titles %q", n, icons, titles)
	}
	// Another server with the same version is another icon.
	f.switchTo(remoteT)
	s.set(ctx, "v2", "stage")
	if n, icons, _ := f.state(); n != 3 || icons[2] != "r1@3" {
		t.Fatalf("other server: fetches %d, icons %q", n, icons)
	}
}

func TestAppIdentityDropsStaleFetch(t *testing.T) {
	ctx := context.Background()
	f, s := newFakeIdentity(localT)
	// The active server changes while its icon loads.
	f.hold = func() { f.switchTo(remoteT) }
	s.set(ctx, "v1", "stage")
	if _, icons, _ := f.state(); len(icons) != 0 {
		t.Fatalf("icon of the previous server shown: %q", icons)
	}
	// A switch (reset) while the icon loads: the app's own title, no icon.
	f.switchTo(localT)
	f.hold = func() { s.reset("Stage Dev") }
	s.set(ctx, "v1", "stage")
	if _, icons, titles := f.state(); len(icons) != 0 || titles[len(titles)-1] != "Stage Dev" {
		t.Fatalf("after reset: icons %q, titles %q", icons, titles)
	}
	// Neither counted as shown: the next set fetches again.
	f.hold = nil
	s.set(ctx, "v1", "stage")
	if n, icons, _ := f.state(); n != 3 || !eq(icons, []string{"local@3"}) {
		t.Fatalf("retry: fetches %d, icons %q", n, icons)
	}
}

func TestAppIdentityErrorsOnlyLog(t *testing.T) {
	ctx := context.Background()
	f, s := newFakeIdentity(localT)
	f.fetchErr = errors.New("GET /icons/icon-512.png: 404 Not Found")
	s.set(ctx, "v1", "stage")
	f.fetchErr = nil
	f.iconErr = errors.New("invalid image")
	s.set(ctx, "v1", "stage")
	f.iconErr = nil
	s.set(ctx, "v1", "stage")
	n, icons, titles := f.state()
	if n != 3 || !eq(icons, []string{"local@3"}) || len(titles) != 3 {
		t.Fatalf("fetches %d, icons %q, titles %q", n, icons, titles)
	}
	if len(f.logs) != 2 || !strings.Contains(f.logs[0], "404") || !strings.Contains(f.logs[1], "invalid image") {
		t.Fatalf("logs %q", f.logs)
	}
	// No target yet (the socket is not known): the title only.
	f2, s2 := newFakeIdentity(target.Target{})
	s2.set(ctx, "v1", "stage")
	if n, _, titles := f2.state(); n != 0 || len(titles) != 1 {
		t.Fatalf("no target: fetches %d, titles %q", n, titles)
	}
}

func TestFetchAppIconOverSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "sti")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var missing atomic.Bool
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != target.SocketHost || r.URL.Path != appIconPath || missing.Load() {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("png"))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	got, err := fetchAppIcon(context.Background(), target.Local(sock))
	if err != nil || string(got) != "png" {
		t.Fatalf("got %q, %v", got, err)
	}
	missing.Store(true)
	if _, err := fetchAppIcon(context.Background(), target.Local(sock)); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404: %v", err)
	}
	if _, err := fetchAppIcon(context.Background(), target.Local("")); err == nil {
		t.Fatal("no socket: no error")
	}
}

func TestWindowTitle(t *testing.T) {
	// The bare server name keeps the app's own (Stage Dev for this build);
	// an older server answers in lowercase.
	for _, name := range []string{"Stage", "stage", ""} {
		if got := windowTitle(name); got != appName {
			t.Errorf("windowTitle(%q) = %q, want %q", name, got, appName)
		}
	}
	if got := windowTitle("Stage · work"); got != "Stage · work" {
		t.Errorf("named title %q", got)
	}
}
