package appicon

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
)

// Paths are the public files Handler serves, ahead of the embedded UI.
var Paths = []string{
	"/manifest.webmanifest",
	"/favicon.ico",
	"/favicon.svg",
	"/favicon-need.svg",
	"/icons/icon-192.png",
	"/icons/icon-512.png",
	"/icons/icon-maskable-512.png",
	"/icons/apple-touch-icon.png",
	BadgePath,
}

// BadgePath is the monochrome notification badge (BadgePNG).
const BadgePath = "/icons/badge-96.png"

// pngs draw the PNG icons by path: rounded where the system shows the icon
// as it is, full-bleed where the system cuts its own shape.
var pngs = map[string]func(Icon) ([]byte, error){
	"/icons/icon-192.png":          func(ic Icon) ([]byte, error) { return ic.RoundedPNG(192) },
	"/icons/icon-512.png":          func(ic Icon) ([]byte, error) { return ic.RoundedPNG(512) },
	"/icons/icon-maskable-512.png": func(ic Icon) ([]byte, error) { return ic.PNG(512) },
	"/icons/apple-touch-icon.png":  func(ic Icon) ([]byte, error) { return ic.PNG(180) },
}

// Handler serves Paths from the icon load resolves now. They are public
// (browsers fetch manifests and icons without credentials) and revalidate
// on every use: an ETag per version, no-cache.
func Handler(load func(context.Context) (Icon, error)) http.Handler {
	var (
		mu      sync.Mutex
		version string
		cache   = map[string][]byte{}
	)
	cached := func(v, path string, render func() ([]byte, error)) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if v != version {
			version, cache = v, map[string][]byte{}
		}
		if b, ok := cache[path]; ok {
			return b, nil
		}
		b, err := render()
		if err != nil {
			return nil, err
		}
		cache[path] = b
		return b, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		ic, err := load(r.Context())
		if err != nil {
			http.Error(w, "icon unavailable", http.StatusServiceUnavailable)
			return
		}
		v := ic.Version()
		var (
			body        []byte
			contentType string
		)
		switch path := r.URL.Path; path {
		case "/manifest.webmanifest":
			body, err = ic.Manifest()
			contentType = "application/manifest+json"
		case BadgePath:
			body, err = cached(v, path, func() ([]byte, error) { return BadgePNG(96) })
			contentType = "image/png"
		case "/favicon.ico":
			body, err = cached(v, path, ic.FaviconICO)
			contentType = "image/x-icon"
		case "/favicon.svg", "/favicon-need.svg":
			body = ic.FaviconSVG(path == "/favicon-need.svg")
			contentType = "image/svg+xml"
		default:
			render, ok := pngs[path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			body, err = cached(v, path, func() ([]byte, error) { return render(ic) })
			contentType = "image/png"
		}
		if err != nil {
			http.Error(w, "icon unavailable", http.StatusInternalServerError)
			return
		}
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", `"`+v+`"`)
		if r.Header.Get("If-None-Match") == `"`+v+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(body)
	})
}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose"`
}

// Manifest is the web app manifest: the app name and versioned icon URLs,
// so an installed app sees a changed icon as new files. id keeps the
// installed app's identity stable; launch_handler reuses an open app window
// for launches and notification clicks (Chromium).
func (ic Icon) Manifest() ([]byte, error) {
	q := "?v=" + ic.Version()
	name := ic.Name()
	type launchHandler struct {
		ClientMode []string `json:"client_mode"`
	}
	return json.MarshalIndent(struct {
		ID              string         `json:"id"`
		Name            string         `json:"name"`
		ShortName       string         `json:"short_name"`
		Description     string         `json:"description"`
		StartURL        string         `json:"start_url"`
		Scope           string         `json:"scope"`
		Display         string         `json:"display"`
		BackgroundColor string         `json:"background_color"`
		ThemeColor      string         `json:"theme_color"`
		Icons           []manifestIcon `json:"icons"`
		LaunchHandler   launchHandler  `json:"launch_handler"`
	}{
		ID: "/", Name: name, ShortName: name, Description: "Plan, launch and review coding agent tasks.",
		StartURL: "/", Scope: "/", Display: "standalone",
		LaunchHandler:   launchHandler{ClientMode: []string{"navigate-existing", "auto"}},
		BackgroundColor: "#ffffff", ThemeColor: "#ffffff",
		Icons: []manifestIcon{
			{Src: "/icons/icon-192.png" + q, Sizes: "192x192", Type: "image/png", Purpose: "any"},
			{Src: "/icons/icon-512.png" + q, Sizes: "512x512", Type: "image/png", Purpose: "any"},
			{Src: "/icons/icon-maskable-512.png" + q, Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
		},
	}, "", "  ")
}
