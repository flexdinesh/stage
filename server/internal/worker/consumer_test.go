package worker

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConsumerRequiresVerifiedOrigin(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer server.Close()
	res, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	w := runner{cfg: Config{URL: server.URL}}
	if !w.verified(res) {
		t.Fatal("verified peer rejected")
	}
	w.cfg.URL = "https://another.example.org"
	if w.verified(res) {
		t.Fatal("different origin accepted")
	}
	res.Request.URL.Host = "another.example.org"
	if w.verified(res) {
		t.Fatal("wrong certificate name accepted")
	}
	w.cfg.URL = server.URL
	res.Request.URL.Host = server.Listener.Addr().String()
	res.TLS.VerifiedChains = nil
	if w.verified(res) {
		t.Fatal("unverified chain accepted")
	}
	res.TLS = nil
	if w.verified(res) {
		t.Fatal("URL alone accepted")
	}
}
