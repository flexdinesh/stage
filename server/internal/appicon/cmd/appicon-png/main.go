// Command appicon-png writes the default Stage app icon as a PNG to
// stdout, drawn by the server's renderer: the ink tile, or with -dev the
// development default (Lemon tile, DEV badge). desktop/app/icon/generate.py
// builds the packaged Stage Dev icon from it.
//
//	go run ./internal/appicon/cmd/appicon-png -size 1024 -dev > dev.png
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/flexdinesh/stage/server/internal/appicon"
)

func main() {
	size := flag.Int("size", 512, "width and height in pixels")
	dev := flag.Bool("dev", false, "the development default (Lemon tile, DEV badge)")
	flag.Parse()
	png, err := appicon.Resolve(appicon.Settings{Style: appicon.StyleDefault}, "", *dev).PNG(*size, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "appicon-png:", err)
		os.Exit(1)
	}
	if _, err := os.Stdout.Write(png); err != nil {
		fmt.Fprintln(os.Stderr, "appicon-png:", err)
		os.Exit(1)
	}
}
