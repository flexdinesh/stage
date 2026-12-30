package notify

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// The production client, connected to a push service on loopback.
func TestPushRedirectIsNotFollowed(t *testing.T) {
	r := newPushRig(t)
	c := newHTTPClient(http.ProxyFromEnvironment)
	c.Transport = r.srv.Client().Transport
	r.n.HTTPClient = c
	r.srv.answer("/phone", http.StatusSeeOther, http.Header{"Location": {r.srv.URL + "/inside"}})
	r.needsInput()
	r.run(0)
	r.want("first try", 1, 1)
	r.run(MaxAge(db.EventNeedsInput) / 2)
	r.want("a redirect is final", 0, 0)
	if n := len(r.srv.requests()); n != 2 {
		t.Fatalf("%d requests, want 2: the redirect was followed", n)
	}
	sub, err := r.store.GetPushSubscription(t.Context(), 0, r.phone())
	if err != nil || sub.LastError == nil || !strings.Contains(*sub.LastError, "303") {
		t.Fatalf("last error %+v %v", sub, err)
	}
}

func TestPushDialsOnlyPublicAddresses(t *testing.T) {
	for _, address := range []string{
		"127.0.0.1:443", "10.0.0.1:443", "172.16.0.1:443", "192.168.1.1:443", "100.64.0.1:443", "169.254.169.254:443", "224.0.0.1:443", "0.0.0.0:443",
		"[::1]:443", "[::]:443", "[fd00::1]:443", "[fe80::1%en0]:443", "[ff0e::1]:443", "[::ffff:127.0.0.1]:443", "[::ffff:100.64.0.1]:443", "[64:ff9b::10.0.0.1]:443", "[64:ff9b::10.0.0.1%en0]:443",
	} {
		if publicOnly("tcp", address, nil) == nil {
			t.Errorf("%s allowed", address)
		}
	}
	for _, address := range []string{"8.8.8.8:443", "100.128.0.1:443", "[2606:4700::1]:443", "[::ffff:8.8.8.8]:443", "[64:ff9b::8.8.8.8]:443"} {
		if err := publicOnly("tcp", address, nil); err != nil {
			t.Errorf("%s: %v", address, err)
		}
	}

	// Wired into the default client: a name that resolves to loopback.
	n, _ := newNotifier(t)
	c, ok := n.HTTPClient.(*http.Client)
	if !ok {
		t.Fatalf("default client is a %T", n.HTTPClient)
	}
	transport, ok := c.Transport.(*publicTransport)
	if !ok {
		t.Fatalf("default transport is a %T", c.Transport)
	}
	srv := newPushServer(t)
	conn, err := transport.direct.DialContext(t.Context(), "tcp", strings.Replace(srv.Listener.Addr().String(), "127.0.0.1", "localhost", 1))
	if err == nil {
		conn.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("dial loopback: %v", err)
	}
}

// The operator's proxy may be on a private address; what it is asked to reach
// may not.
func TestPushThroughPrivateProxy(t *testing.T) {
	var asked []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.Host)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxy.Close()
	at, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := newHTTPClient(http.ProxyURL(at))
	for _, endpoint := range []string{"https://10.0.0.1/x", "https://127.1/x", "https://localhost/x", "https://push.example/x"} {
		if resp, err := c.Post(endpoint, "", strings.NewReader("x")); err == nil {
			resp.Body.Close()
			t.Errorf("%s answered %d", endpoint, resp.StatusCode)
		}
	}
	if want := []string{"CONNECT push.example:443"}; !slices.Equal(asked, want) {
		t.Fatalf("proxy asked for %q, want %q", asked, want)
	}
}
