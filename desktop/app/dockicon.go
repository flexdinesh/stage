package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"runtime"

	"github.com/egoist/mygo"
)

// The macOS icon tile. Apple's grid draws an 824-unit tile centered on a
// 1024-unit canvas. Each corner is a superellipse quarter: cornerExtent is
// its share of the tile's side, cornerPower its exponent (fitted to the
// tiles macOS 26 draws).
const (
	gridTile     = 824.0
	gridMargin   = (1024 - gridTile) / 2
	cornerExtent = 0.39
	cornerPower  = 3.4
)

// maxIconSide bounds the server's icon before it is decoded.
const maxIconSide = 2048

// setDockIcon shows the server's square app icon, shaped for macOS: the
// system shapes the packaged icon, but draws one set at run time as it is.
// Linux keeps the square.
func setDockIcon(icon []byte) error {
	if runtime.GOOS == "darwin" {
		shaped, err := dockIcon(icon)
		if err != nil {
			return err
		}
		icon = shaped
	}
	return mygo.App.Dock.SetIcon(icon)
}

// dockIcon insets a full-bleed square PNG on a transparent canvas and
// rounds its corners, so it sits in the Dock at its neighbors' size and
// shape. The canvas grows around the artwork, which is never resampled.
func dockIcon(icon []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(icon))
	if err != nil {
		return nil, err
	}
	if cfg.Width != cfg.Height || cfg.Width > maxIconSide {
		return nil, fmt.Errorf("icon is %d×%d, want a square of at most %d", cfg.Width, cfg.Height, maxIconSide)
	}
	src, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return nil, err
	}
	side := cfg.Width
	margin := int(math.Round(float64(side) * gridMargin / gridTile))
	dst := image.NewRGBA(image.Rect(0, 0, side+2*margin, side+2*margin))
	tile := image.Rect(margin, margin, margin+side, margin+side)
	draw.DrawMask(dst, tile, src, src.Bounds().Min, tileMask(side), image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// tileMask is the anti-aliased rounded tile filling side×side.
func tileMask(side int) *image.Alpha {
	const lines = 8 // sample lines per pixel row
	mask := image.NewAlpha(image.Rect(0, 0, side, side))
	for y := range side {
		row := min(y, side-1-y)
		var insets [lines]float64
		for i := range insets {
			insets[i] = cornerInset(float64(row)+(float64(i)+0.5)/lines, float64(side))
		}
		for x := range side {
			col := float64(min(x, side-1-x))
			covered := 0.0
			for _, inset := range insets {
				covered += min(max(col+1-inset, 0), 1)
			}
			mask.SetAlpha(x, y, color.Alpha{A: uint8(math.Round(covered / lines * 255))})
		}
	}
	return mask
}

// cornerInset is how far a tile's side edge sits in from its straight line
// at depth from the top or bottom edge.
func cornerInset(depth, side float64) float64 {
	extent := cornerExtent * side
	if depth >= extent {
		return 0
	}
	return extent * (1 - math.Pow(1-math.Pow(1-depth/extent, cornerPower), 1/cornerPower))
}
