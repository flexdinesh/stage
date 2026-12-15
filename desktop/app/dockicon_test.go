package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"
)

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testIcon is a full-bleed square with a marker in its center.
func testIcon(side int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 11, G: 13, B: 20, A: 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(side/4, side/4, side*3/4, side/2), image.NewUniform(color.RGBA{R: 227, G: 195, B: 65, A: 255}), image.Point{}, draw.Src)
	return img
}

func TestDockIconFitsTheMacOSGrid(t *testing.T) {
	const side, margin, canvas = 512, 62, 636 // 824/1024 of the canvas
	src := testIcon(side)
	out, err := dockIcon(encodePNG(t, src))
	if err != nil {
		t.Fatal(err)
	}
	got, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != image.Rect(0, 0, canvas, canvas) {
		t.Fatalf("canvas %v, want %d×%d", got.Bounds(), canvas, canvas)
	}
	alpha := func(x, y int) uint32 {
		_, _, _, a := got.At(x, y).RGBA()
		return a
	}
	tile := image.Rect(margin, margin, margin+side, margin+side)
	partial := 0
	for y := range canvas {
		for x := range canvas {
			a := alpha(x, y)
			if !(image.Point{X: x, Y: y}).In(tile) && a != 0 {
				t.Fatalf("margin pixel %d,%d has alpha %#x", x, y, a)
			}
			if a != alpha(canvas-1-x, y) || a != alpha(x, canvas-1-y) {
				t.Fatalf("shape is not symmetric at %d,%d", x, y)
			}
			if a != 0 && a != 0xffff {
				partial++
			}
		}
	}
	if partial == 0 {
		t.Error("corners are not anti-aliased")
	}
	// The tile reaches the middle of each side; its corners are cut.
	if alpha(canvas/2, margin) != 0xffff || alpha(margin, canvas/2) != 0xffff {
		t.Error("the tile does not reach its sides")
	}
	if alpha(margin, margin) != 0 || alpha(margin+20, margin+20) != 0 {
		t.Error("the corner is not cut")
	}
	// The artwork keeps its pixels.
	for _, p := range []image.Point{{X: 100, Y: 100}, {X: 128, Y: 128}, {X: 127, Y: 200}, {X: 256, Y: 255}, {X: 256, Y: 256}, {X: 400, Y: 400}} {
		want := color.RGBAModel.Convert(src.At(p.X, p.Y))
		if c := color.RGBAModel.Convert(got.At(p.X+margin, p.Y+margin)); c != want {
			t.Errorf("artwork at %v is %v, want %v", p, c, want)
		}
	}
}

func TestDockIconRejectsUnusableImages(t *testing.T) {
	for name, icon := range map[string][]byte{
		"not a PNG":  []byte("png"),
		"empty":      nil,
		"not square": encodePNG(t, image.NewRGBA(image.Rect(0, 0, 64, 32))),
		"too large":  encodePNG(t, image.NewGray(image.Rect(0, 0, maxIconSide+1, maxIconSide+1))),
		"truncated":  encodePNG(t, testIcon(64))[:60],
	} {
		if out, err := dockIcon(icon); err == nil {
			t.Errorf("%s: no error, %d bytes", name, len(out))
		}
	}
}
