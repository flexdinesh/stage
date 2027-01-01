// Command appicon-png writes the default Stage app icon as a PNG to
// stdout, drawn by the server's renderer: the ink tile, or with -dev the
// development server's orange DEV icon. desktop/app/icon/generate.py builds
// the packaged desktop icons from it, and the website's favicon.ico.
//
//	go run ./internal/appicon/cmd/appicon-png -size 1024 -shape rounded -dev > dev.png
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/flexdinesh/stage/server/internal/appicon"
)

func main() {
	size := flag.Int("size", 512, "width and height in pixels")
	dev := flag.Bool("dev", false, "the development server's icon (orange, DEV band)")
	shape := flag.String("shape", "square", "square (full-bleed), rounded, favicon (the tab icon) or ico (favicon.ico, no -size)")
	flag.Parse()
	icon := appicon.Resolve(appicon.Settings{Style: appicon.StyleDefault}, "", *dev)
	var png []byte
	var err error
	switch *shape {
	case "square":
		png, err = icon.PNG(*size)
	case "rounded":
		png, err = icon.RoundedPNG(*size)
	case "favicon":
		png, err = icon.FaviconPNG(*size)
	case "ico":
		png, err = icon.FaviconICO()
	default:
		err = fmt.Errorf("unknown shape %q", *shape)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "appicon-png:", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(png); err != nil {
		fmt.Fprintln(os.Stderr, "appicon-png:", err)
		os.Exit(1)
	}
}
