package notify

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// newHTTPClient sends push requests, whose endpoints clients choose, to
// public hosts only (docs/api/notifications.md "Push endpoints"). A redirect
// is an answer like any other: it is not followed. proxy names a request's
// outbound proxy, as in http.Transport.
func newHTTPClient(proxy func(*http.Request) (*url.URL, error)) *http.Client {
	direct := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, Control: publicOnly}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	proxied := direct.Clone()
	proxied.Proxy = proxy
	proxied.DialContext = (&net.Dialer{Timeout: 30 * time.Second}).DialContext
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &publicTransport{proxy: proxy, direct: direct, proxied: proxied},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// publicTransport refuses requests to a host that is not public. direct
// checks every address it dials too, whatever the name resolved to. proxied
// dials only the operator's proxy, which may be on a private address and
// resolves the name itself.
type publicTransport struct {
	proxy           func(*http.Request) (*url.URL, error)
	direct, proxied *http.Transport
}

func (t *publicTransport) RoundTrip(q *http.Request) (*http.Response, error) {
	proxy, err := t.proxy(q)
	if !db.PublicHost(q.URL.Hostname()) {
		err = errors.New("the endpoint is not on a public host")
	}
	if err != nil {
		if q.Body != nil {
			_ = q.Body.Close()
		}
		return nil, err
	}
	if proxy == nil {
		return t.direct.RoundTrip(q)
	}
	return t.proxied.RoundTrip(q)
}

// publicOnly is a net.Dialer Control: it runs once the name is resolved,
// before each connection.
func publicOnly(_, address string, _ syscall.RawConn) error {
	to, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !db.PublicAddr(to.Addr()) {
		return fmt.Errorf("%s is not a public address", to.Addr())
	}
	return nil
}
