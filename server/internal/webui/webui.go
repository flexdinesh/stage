// Package webui serves the embedded SPA build (apps/web/dist copied into ./dist).
package webui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/appicon"
)

//go:embed all:dist
var dist embed.FS

// Handler serves static files from dist, falling back to index.html for client
// routes. With an empty dist (dev: Vite serves the UI) it returns a hint.
// The initial HTML includes the server's name and versioned Home Screen
// icon even before sign-in. On error the built defaults stay.
func Handler(loadIcon func(context.Context) (appicon.Icon, error)) http.Handler {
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
		if icon, err := loadIcon(r.Context()); err == nil {
			page = withIdentity(index, icon)
		}
		// Open apps recheck this page for a newer build (apps/web/src/platform/appUpdates.ts): an unchanged one is a 304.
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(page)))
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page))
	})
}

var (
	titleTag   = regexp.MustCompile(`<title>[^<]*</title>`)
	appleTitle = regexp.MustCompile(`(<meta name="apple-mobile-web-app-title" content=")[^"]*(")`)
)

// iOS prefers the Apple title and touch icon over the manifest.
func withIdentity(index []byte, icon appicon.Icon) []byte {
	const touch = `href="/icons/apple-touch-icon.png`
	out := bytes.Replace(index, []byte(touch+`"`), []byte(touch+"?v="+icon.Version()+`"`), 1)
	esc := []byte(html.EscapeString(icon.Name()))
	out = titleTag.ReplaceAllFunc(out, func([]byte) []byte {
		return append(append([]byte("<title>"), esc...), "</title>"...)
	})
	return appleTitle.ReplaceAllFunc(out, func(m []byte) []byte {
		sub := appleTitle.FindSubmatch(m)
		return append(append(append([]byte{}, sub[1]...), esc...), sub[2]...)
	})
}
