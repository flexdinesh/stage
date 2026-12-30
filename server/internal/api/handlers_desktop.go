package api

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// DesktopHeader names the deep-link scheme (its identity) of the desktop
// app sending a request (docs/api/desktop.md).
const DesktopHeader = "Stage-Desktop"

const (
	// desktopRecent is how long after its last request an account's desktop
	// app counts as in use.
	desktopRecent = 24 * time.Hour
	// desktopOpenTTL is how long an open waits for the app's answer.
	desktopOpenTTL = 2 * time.Minute
	// maxDesktopOpens caps the waiting opens, oldest dropped first.
	maxDesktopOpens = 1000
)

var desktopScheme = regexp.MustCompile(`^stage(-[a-z0-9-]{1,40})?$`)

// desktopApps remembers, in memory, the desktop app each account uses and
// the links browsers handed to one. A restart forgets both: a running app
// is seen again with its next request.
type desktopApps struct {
	mu    sync.Mutex
	now   func() time.Time
	seen  map[int64]desktopSeen
	opens []desktopOpen
}

type desktopSeen struct {
	scheme string
	at     time.Time
}

type desktopOpen struct {
	code    string
	account int64
	at      time.Time
	opened  bool
}

func newDesktopApps() *desktopApps {
	return &desktopApps{now: time.Now, seen: map[int64]desktopSeen{}}
}

// record notes a request from account's desktop app.
func (d *desktopApps) record(account int64, scheme string) {
	if !desktopScheme.MatchString(scheme) {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.seen[account] = desktopSeen{scheme, d.now()}
}

// app is account's desktop app; ok false when none was seen.
func (d *desktopApps) app(account int64) (scheme string, recent, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.seen[account]
	return s.scheme, ok && d.now().Sub(s.at) < desktopRecent, ok
}

// open starts waiting for account's app and returns the one-time code.
func (d *desktopApps) open(account int64) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune()
	if len(d.opens) >= maxDesktopOpens {
		d.opens = d.opens[1:]
	}
	o := desktopOpen{code: rand.Text(), account: account, at: d.now()}
	d.opens = append(d.opens, o)
	return o.code
}

// find runs fn on account's waiting open; false when there is none.
func (d *desktopApps) find(account int64, code string, fn func(*desktopOpen)) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prune()
	for i := range d.opens {
		if o := &d.opens[i]; o.code == code && o.account == account {
			fn(o)
			return true
		}
	}
	return false
}

// prune drops expired opens (they are in time order).
func (d *desktopApps) prune() {
	i := 0
	for i < len(d.opens) && d.now().Sub(d.opens[i].at) >= desktopOpenTTL {
		i++
	}
	d.opens = d.opens[i:]
}

// seeDesktop records the desktop app a request names.
func (s *server) seeDesktop(r *http.Request) {
	scheme := r.Header.Get(DesktopHeader)
	if scheme == "" {
		return
	}
	if actor, ok := principal.From(r.Context()); ok && (actor.IsHuman() || actor.Kind == principal.Personal) {
		s.desktop.record(actor.AccountID, scheme)
	}
}

func desktopAccount(r *http.Request) int64 {
	actor, _ := principal.From(r.Context())
	return actor.AccountID
}

// desktopJSON is GET /api/desktop.
type desktopJSON struct {
	// Seen: the caller used a desktop app with this server.
	Seen bool `json:"seen"`
	// Recent: within desktopRecent.
	Recent bool `json:"recent"`
}

func (s *server) desktopApp(w http.ResponseWriter, r *http.Request) error {
	_, recent, ok := s.desktop.app(desktopAccount(r))
	writeJSON(w, http.StatusOK, desktopJSON{Seen: ok, Recent: recent})
	return nil
}

// openInDesktop makes the deep link that opens path in the caller's
// desktop app, with a one-time code the app answers with.
func (s *server) openInDesktop(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	u, err := url.Parse(body.Path)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return db.Invalid("path must be an app path, e.g. /tasks/12")
	}
	account := desktopAccount(r)
	q := u.Query()
	// The address the browser uses is the one to offer a desktop that does
	// not know this server yet.
	base := s.publicURL()
	if base == "" {
		base = r.Header.Get("Origin")
	}
	if base != "" {
		q.Set("url", base)
	}
	code := s.desktop.open(account)
	q.Set("open", code)
	writeJSON(w, http.StatusCreated, map[string]string{"code": code, "link": s.deepLink(account, u.EscapedPath(), q)})
	return nil
}

func (s *server) desktopOpened(w http.ResponseWriter, r *http.Request) error {
	opened := false
	if !s.desktop.find(desktopAccount(r), r.PathValue("code"), func(o *desktopOpen) { opened = o.opened }) {
		return fmt.Errorf("open code: %w", db.ErrNotFound)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"opened": opened})
	return nil
}

func (s *server) confirmDesktopOpen(w http.ResponseWriter, r *http.Request) error {
	if !s.desktop.find(desktopAccount(r), r.PathValue("code"), func(o *desktopOpen) { o.opened = true }) {
		return fmt.Errorf("open code: %w", db.ErrNotFound)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) publicURL() string { return strings.TrimRight(s.Config.PublicURL, "/") }

// installation is the durable id deep links name this server by.
func (s *server) installation() string {
	if s.Access != nil {
		return s.Access.id
	}
	return s.InstallationID
}

// deepLink is path as the desktop app's link to this server.
func (s *server) deepLink(account int64, path string, q url.Values) string {
	scheme, _, ok := s.desktop.app(account)
	if !ok {
		scheme = buildinfo.Identity
	}
	if id := s.installation(); id != "" {
		q.Set("server", id)
	}
	link := scheme + ":/" + path
	if len(q) > 0 {
		link += "?" + q.Encode()
	}
	return link
}

// stageLink is the link that opens a record in Stage: its page at the
// public URL, else a deep link naming this server. On Teams v1 it names the
// request's team.
func (s *server) stageLink(ctx context.Context, prefix string, id int64) string {
	path := prefix + strconv.FormatInt(id, 10)
	if t, ok := teamFrom(ctx); ok && s.Access != nil {
		path = "/t/" + strconv.FormatInt(t.ID, 10) + path
	}
	if base := s.publicURL(); base != "" {
		return base + path
	}
	return s.deepLink(db.ActingUser(ctx), path, url.Values{})
}
