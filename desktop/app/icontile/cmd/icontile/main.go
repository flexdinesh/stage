// Command icontile draws the macOS form of a packaged icon: a full-bleed
// square PNG on stdin, cut to the tile and padded to -size on stdout. With
// -side it prints the side the square must have. Used by
// desktop/app/icon/generate.py.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/flexdinesh/stage/desktop/app/icontile"
)

func main() {
	size := flag.Int("size", 1024, "canvas width and height in pixels")
	side := flag.Bool("side", false, "print the tile's side and exit")
	flag.Parse()
	if *side {
		fmt.Println(icontile.Side(*size))
		return
	}
	if err := run(*size); err != nil {
		fmt.Fprintln(os.Stderr, "icontile:", err)
		os.Exit(1)
	}
}

func run(size int) error {
	icon, err := io.ReadAll(os.Stdin)
	if err != nil {
		return err
	}
	out, err := icontile.Shape(icon, func(side int) int { return (size - side) / 2 })
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(out)
	return err
}
