package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/flexdinesh/stage/desktop/app/launch"
	"github.com/flexdinesh/stage/desktop/app/nav"
	"github.com/flexdinesh/stage/desktop/app/target"
)

// Link notice kinds.
const (
	noticeSwitched = "switched"
	noticeUnknown  = "unknown"
)

// linkSettle bounds how long a link waits for a server the app has not
// learned yet: the active one while it starts, the others' answers.
const linkSettle = 20 * time.Second

// probeTimeout bounds asking one server who it is.
const probeTimeout = 3 * time.Second

// LinkNotice is what the page tells about the last opened link
// (docs/desktop.md, Links): the app switched servers for it, or it names a
// server that is not saved. Kind "" is none.
type LinkNotice struct {
	// Kind is "", "switched" or "unknown".
	Kind string `json:"kind"`
	// Path is the app path the link opens.
	Path string `json:"path"`
	// FromID and FromName are the server shown before a switch.
	FromID   string `json:"fromId"`
	FromName string `json:"fromName"`
	// ToName is the server switched to.
	ToName string `json:"toName"`
	// Installation and URL are what an unknown link says about its server;
	// URL is "" when it names no address.
	Installation string `json:"installation"`
	URL          string `json:"url"`
}

// LinkedServer is a server to save for a link that named it.
type LinkedServer struct {
	ServerInput
	// Installation is the id the server must answer with.
	Installation string `json:"installation"`
	// Path is the app path to open there.
	Path string `json:"path"`
}

var (
	errOtherServer = errors.New("A different Stage server answers at this address. Nothing was saved. Check the URL, or ask for a new link.")
	errNoServer    = errors.New("No Stage server answers at this address. Nothing was saved. Check the URL and that the server is running.")
)

// openLink shows a deep link's path on the server the link names: the
// active one, a saved one (switching to it), or, when no saved server
// answers to its id, a notice that offers to add it. A link that names no
// server opens on the active one. The link's address is never dialed here.
func (h *host) openLink(raw, path string) {
	id, base := nav.LinkServer(raw)
	if id == "" || h.servers == nil {
		h.navigate(path)
		return
	}
	if t, ok := h.servers.ByInstallation(id); ok {
		h.openOn(t, path)
		return
	}
	h.show()
	go func() {
		if t, ok := h.findServer(id); ok {
			h.openOn(t, path)
			return
		}
		h.setNotice(LinkNotice{Kind: noticeUnknown, Path: path, Installation: id, URL: base})
	}()
}

// openOn shows path on server t, switching to it first.
func (h *host) openOn(t target.Target, path string) {
	from := h.l.Active()
	if from.ID != t.ID {
		if err := h.switchTo(t.ID); err != nil {
			log.Printf("stage desktop: link: switch to %s: %v", t.ID, err)
			h.show()
			return
		}
		h.setNotice(LinkNotice{Kind: noticeSwitched, Path: path, FromID: from.ID, FromName: from.Name, ToName: t.Name})
	}
	h.navigate(path)
}

// openWeb opens a web page: a record's page on a server this app knows in
// the app, any other in the default browser.
func (h *host) openWeb(raw string) error {
	if base, path, ok := nav.WebRecord(raw); ok && h.servers != nil {
		if t, ok := h.servers.ByURL(base); ok {
			h.openOn(t, path)
			return nil
		}
	}
	return openExternal(raw)
}

// findServer asks the saved servers that never said who they are, and waits
// for the active one while it starts.
func (h *host) findServer(id string) (target.Target, bool) {
	deadline := time.Now().Add(linkSettle)
	var wg sync.WaitGroup
	for _, t := range h.servers.Unlearned() {
		wg.Go(func() { h.learn(t) })
	}
	wg.Wait()
	for {
		if t, ok := h.servers.ByInstallation(id); ok {
			return t, true
		}
		if h.l.State().Phase != launch.PhaseStarting || time.Now().After(deadline) {
			// A ready server is learned just after the state changes.
			h.learn(h.l.Active())
			return h.servers.ByInstallation(id)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// identify asks t who it is; it needs no sign-in.
func identify(ctx context.Context, t target.Target) (target.Known, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	var status struct {
		InstallationID string `json:"installationId"`
		CanonicalURL   string `json:"canonicalUrl"`
	}
	if err := launch.TargetGetter(ctx, t, "/api/auth/status", &status); err != nil {
		return target.Known{}, err
	}
	public := status.CanonicalURL
	if public == "" {
		var health launch.Health
		if err := launch.TargetGetter(ctx, t, "/api/health", &health); err != nil {
			return target.Known{}, err
		}
		if health.PublicURL != nil {
			public = *health.PublicURL
		}
	}
	if u, err := target.NormalizeURL(public); err == nil {
		public = u
	} else {
		public = ""
	}
	return target.Known{Installation: status.InstallationID, PublicURL: public}, nil
}

// learn saves what t says about itself; a stopped or unanswering server
// keeps what it said before.
func (h *host) learn(t target.Target) {
	if !t.Remote() {
		t = h.l.LocalTarget()
	}
	if h.servers == nil || (!t.Remote() && t.Socket == "") {
		return
	}
	k, err := identify(context.Background(), t)
	if err != nil {
		return
	}
	if h.servers.Known(t.ID) == k {
		return
	}
	if err := h.servers.Learn(t, k); err != nil {
		log.Printf("stage desktop: servers: %v", err)
	}
	h.serversChanged()
}

func (h *host) setNotice(n LinkNotice) {
	h.mu.Lock()
	h.notice = n
	h.mu.Unlock()
	_ = LinkNoticeChanged.Broadcast(n)
}

// LinkNotice is the current link notice.
func (d *Desktop) LinkNotice() LinkNotice {
	d.h.mu.Lock()
	defer d.h.mu.Unlock()
	return d.h.notice
}

// DismissLinkNotice forgets the current link notice.
func (d *Desktop) DismissLinkNotice() { d.h.setNotice(LinkNotice{}) }

// verifyServer checks that rawURL is the server with an installation id and
// returns its canonical address and what it says about itself.
func verifyServer(ctx context.Context, rawURL, installation string) (string, target.Known, error) {
	u, err := target.NormalizeURL(rawURL)
	if err != nil {
		return "", target.Known{}, err
	}
	k, err := identify(ctx, target.Target{ID: "link", Kind: target.KindRemote, URL: u})
	switch {
	case err != nil:
		return "", target.Known{}, fmt.Errorf("%w (%v)", errNoServer, err)
	case installation == "" || k.Installation != installation:
		return "", target.Known{}, errOtherServer
	}
	return u, k, nil
}

// AddLinkedServer saves the server a link named and opens the link there.
// It is saved only when the address answers with the link's installation.
func (d *Desktop) AddLinkedServer(ctx context.Context, in LinkedServer) error {
	h := d.h
	if h.servers == nil || h.l == nil {
		return errNotRunning
	}
	u, k, err := verifyServer(ctx, in.URL, in.Installation)
	if err != nil {
		return err
	}
	path, ok := h.policy().DeepLink(h.identity() + ":/" + in.Path)
	if !ok {
		return errors.New("this link opens no Stage page")
	}
	t, err := h.servers.Add(in.Name, u)
	if err != nil {
		return err
	}
	if err := h.servers.Learn(t, k); err != nil {
		log.Printf("stage desktop: servers: %v", err)
	}
	h.listChanged()
	h.setNotice(LinkNotice{})
	if err := h.switchTo(t.ID); err != nil {
		return err
	}
	h.navigate(path)
	return nil
}
