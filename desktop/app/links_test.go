package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A link's server is saved only when its address answers with the id the
// link names.
func TestVerifyServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/status":
			_, _ = w.Write([]byte(`{"mode":"personal","installationId":"studio"}`))
		case "/api/health":
			_, _ = w.Write([]byte(`{"service":"stage","publicUrl":"https://studio.example/"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	u, k, err := verifyServer(context.Background(), srv.URL+"/", "studio")
	if err != nil || u != srv.URL || k.Installation != "studio" || k.PublicURL != "https://studio.example" {
		t.Fatalf("verifyServer = %q %+v %v", u, k, err)
	}
	for _, id := range []string{"lab", ""} {
		if _, _, err := verifyServer(context.Background(), srv.URL, id); !errors.Is(err, errOtherServer) {
			t.Errorf("installation %q: %v", id, err)
		}
	}
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	if _, _, err := verifyServer(context.Background(), down.URL, "studio"); !errors.Is(err, errNoServer) {
		t.Errorf("nothing there: %v", err)
	}
}
