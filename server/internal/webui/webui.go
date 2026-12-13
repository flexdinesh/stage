// Package webui serves the embedded SPA build (apps/web/dist copied into ./dist).
package webui

import (
	"context"
	"embed"
	"errors"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler serves static files from dist, falling back to index.html for client
// routes. With an empty dist (dev: Vite serves the UI) it returns a hint.
// appName names the app in index.html's <title> and iOS Home Screen title
// (DESIGN.md "Brand mark"); on an error the built name stays.
func Handler(appName func(context.Context) (string, error)) http.Handler {
	root, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // embed path is static; cannot fail
	}
	index, err := fs.ReadFile(root, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web UI not built; use the Vite dev server (mise run dev) or mise run build", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(root, name); err == nil && !info.IsDir() {
				// The manifest and app icons are not here: the server draws
				// them (internal/appicon).
				if name == "sw.js" {
					w.Header().Set("Cache-Control", "no-cache") // browsers must see SW updates
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		page := index
		if name, err := appName(r.Context()); err == nil {
			page = Named(index, name)
		}
		_, _ = w.Write(page)
	})
}

var (
	titleTag   = regexp.MustCompile(`<title>[^<]*</title>`)
	appleTitle = regexp.MustCompile(`(<meta name="apple-mobile-web-app-title" content=")[^"]*(")`)
)

// Named sets the page's <title> and its apple-mobile-web-app-title (iOS
// reads it ahead of the manifest when adding to the Home Screen) to name.
func Named(index []byte, name string) []byte {
	esc := []byte(html.EscapeString(name))
	out := titleTag.ReplaceAllFunc(index, func([]byte) []byte {
		return append(append([]byte("<title>"), esc...), "</title>"...)
	})
	return appleTitle.ReplaceAllFunc(out, func(m []byte) []byte {
		sub := appleTitle.FindSubmatch(m)
		return append(append(append([]byte{}, sub[1]...), esc...), sub[2]...)
	})
}
