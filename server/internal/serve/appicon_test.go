package serve_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The app icon files and manifest are drawn by the server (ahead of the
// embedded UI's copies), public, and follow the stored icon choice.
func TestAppIconRoutes(t *testing.T) {
	isolate(t)
	data := t.TempDir()
	i := start(t, cfg(t, data, freePort(t)), newT3())
	a := i.ready.Listeners[0]
	hc, base := httpFor(a)
	get := func(path string) *http.Response {
		t.Helper()
		res, err := hc.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	for path, typ := range map[string]string{
		"/favicon.svg":                 "image/svg+xml",
		"/favicon-need.svg":            "image/svg+xml",
		"/icons/icon-192.png":          "image/png",
		"/icons/icon-maskable-512.png": "image/png",
		"/icons/apple-touch-icon.png":  "image/png",
		"/icons/badge-96.png":          "image/png",
	} {
		if res := get(path); res.StatusCode != 200 || res.Header.Get("Content-Type") != typ || res.Header.Get("ETag") == "" {
			t.Fatalf("%s: %d %v", path, res.StatusCode, res.Header)
		}
	}
	manifest := func() (name, src string) {
		t.Helper()
		var m struct {
			Name  string `json:"name"`
			Icons []struct {
				Src string `json:"src"`
			} `json:"icons"`
		}
		body, err := io.ReadAll(get("/manifest.webmanifest").Body)
		if err != nil || json.Unmarshal(body, &m) != nil || len(m.Icons) == 0 {
			t.Fatalf("manifest %s, %v", body, err)
		}
		return m.Name, m.Icons[0].Src
	}
	put := func(path, body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("PUT %s %d", path, res.StatusCode)
		}
	}
	name, src := manifest()
	if name != "Stage" || !strings.Contains(src, "?v=") {
		t.Fatalf("stock manifest %q %q", name, src)
	}
	// A customized icon changes the files, not the name.
	put("/api/appearance/icon", `{"style":"tile","color":"teal","initials":""}`)
	name2, src2 := manifest()
	if name2 != "Stage" || src2 == src {
		t.Fatalf("customized manifest %q %q", name2, src2)
	}
	put("/api/appearance/name", `{"suffix":" work "}`)
	if name3, src3 := manifest(); name3 != "Stage · work" || src3 == src2 {
		t.Fatalf("named manifest %q %q", name3, src3)
	}
	if err := i.stop(t); err != nil {
		t.Fatal(err)
	}
	free(t, data)
}
