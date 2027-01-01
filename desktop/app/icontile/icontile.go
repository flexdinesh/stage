// Package icontile cuts a square app icon to the macOS tile: inset on a
// transparent canvas with rounded corners, so it sits in the Dock at its
// neighbors' size and shape.
package icontile

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// Apple's grid draws an 824-unit tile centered on a 1024-unit canvas. Each
// corner is a superellipse quarter: cornerExtent is its share of the tile's
// side, cornerPower its exponent (fitted to the tiles macOS 26 draws).
const (
	gridTile     = 824.0
	gridCanvas   = 1024.0
	cornerExtent = 0.39
	cornerPower  = 3.4
)

// maxSide bounds an icon before it is decoded.
const maxSide = 2048

// Margin is the space around a tile of side pixels.
func Margin(side int) int {
	return int(math.Round(float64(side) * (gridCanvas - gridTile) / 2 / gridTile))
}

// Side is the tile's side on a canvas of size pixels; the margin is
// (size-Side)/2.
func Side(size int) int {
	return size - 2*int(math.Round(float64(size)*(gridCanvas-gridTile)/2/gridCanvas))
}

// Shape rounds the corners of a full-bleed square PNG and adds margin
// transparent pixels around it. The artwork is never resampled.
func Shape(icon []byte, margin func(side int) int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(icon))
	if err != nil {
		return nil, err
	}
	if cfg.Width != cfg.Height || cfg.Width > maxSide {
		return nil, fmt.Errorf("icon is %d×%d, want a square of at most %d", cfg.Width, cfg.Height, maxSide)
	}
	src, err := png.Decode(bytes.NewReader(icon))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, ShapeImage(src, margin(cfg.Width))); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ShapeImage is Shape for a decoded square image.
func ShapeImage(src image.Image, margin int) *image.RGBA {
	side := src.Bounds().Dx()
	dst := image.NewRGBA(image.Rect(0, 0, side+2*margin, side+2*margin))
	tile := image.Rect(margin, margin, margin+side, margin+side)
	draw.DrawMask(dst, tile, src, src.Bounds().Min, tileMask(side), image.Point{}, draw.Src)
	return dst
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
