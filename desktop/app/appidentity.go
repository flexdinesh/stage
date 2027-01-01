package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// devIdentity is the developer app's build identity (appIdentity).
const devIdentity = "stage-dev"

// appIconPath is the active server's generated 512px app icon (public, no
// session): full-bleed on macOS, where setDockIcon cuts the tile, else
// rounded.
func appIconPath() string {
	if runtime.GOOS == "darwin" {
		return "/icons/icon-maskable-512.png"
	}
	return "/icons/icon-512.png"
}

// identityShell is where the app identity shows: the Dock icon (macOS;
// the GTK default window icon on Linux) and the main window's title.
type identityShell struct {
	target   func() target.Target
	fetch    func(context.Context, target.Target) ([]byte, error)
	setIcon  func([]byte) error
	setTitle func(string)
	// keepIcon keeps the packaged icon whatever the server draws: Stage Dev
	// must never look like a stable install.
	keepIcon bool
	logf     func(string, ...any)

	mu      sync.Mutex
	gen     uint64        // bumped by every set and reset
	shown   target.Target // whose icon is shown
	version string        // its icon version; "" for the packaged icon
}

// set shows the active server's app name and icon: the title at once, the
// icon once fetched, unless this server's iconVersion already shows. A
// fetch that a later set or reset (a server switch) overtook is dropped.
// Errors only log: the identity is cosmetic. The shell calls run outside
// mu (they may wait for the main thread).
func (s *identityShell) set(ctx context.Context, iconVersion, name string) {
	if s == nil {
		return // a host without a shell (tests)
	}
	t := s.target()
	s.mu.Lock()
	s.gen++
	gen := s.gen
	same := s.version != "" && s.version == iconVersion && s.shown.Same(t)
	s.mu.Unlock()
	s.setTitle(name)
	if s.keepIcon || same || t.IsZero() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	png, err := s.fetch(ctx, t)
	if err != nil {
		s.logf("stage desktop: app icon: %v", err)
		return
	}
	if !s.current(gen, t) {
		return
	}
	if err := s.setIcon(png); err != nil {
		s.logf("stage desktop: app icon: %v", err)
		return
	}
	s.mu.Lock()
	s.shown, s.version = t, iconVersion
	s.mu.Unlock()
}

// current reports whether the set numbered gen for t is still the latest.
func (s *identityShell) current(gen uint64, t target.Target) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return gen == s.gen && s.target().Same(t)
}

// reset follows a switch to another server: the app's own title until the
// new server's page sets its identity, and any fetch in flight dropped.
// The icon stays until then (Linux cannot restore the packaged one).
func (s *identityShell) reset(title string) {
	if s == nil {
		return // a host without a shell (tests)
	}
	s.mu.Lock()
	s.gen++
	s.mu.Unlock()
	s.setTitle(title)
}

// fetchAppIcon reads t's app icon over t's own transport (the socket, or
// TCP/TLS to a remote).
func fetchAppIcon(ctx context.Context, t target.Target) ([]byte, error) {
	tr := t.Transport()
	tr.DisableKeepAlives = true
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL()+appIconPath(), nil)
	if err != nil {
		return nil, err
	}
	req.Host = t.Host()
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", appIconPath(), res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}

// windowTitle is the main window's title for a server's app name. A bare
// name ("Stage", or "stage" from an older server) gives the app's own. Else
// the stable app takes the server's name ("Stage · work", "Stage Dev" on a
// development server), and Stage Dev keeps its own name before the server's
// suffix ("Stage Dev · work").
func windowTitle(app, identity, name string) string {
	if name == "" || name == "Stage" || name == "stage" {
		return app
	}
	if identity != devIdentity {
		return name
	}
	if _, suffix, ok := strings.Cut(name, " · "); ok {
		return app + " · " + suffix
	}
	return app
}
