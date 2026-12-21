package appicon

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// geistBlack is Geist Black (OFL, font/OFL.txt) subset to A-Z and 0-9: the
// badge initials.
//
//go:embed font/geist-black-subset.ttf
var geistBlack []byte

var badgeFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(geistBlack) })

// Geometry, in the 512-unit space of apps/web/public/logo.svg. Every
// style keeps its art inside the maskable safe zone (a circle of radius
// 40%), so one drawing serves the any and maskable icons.
const (
	unit = 512.0
	// A badge is a plate under the steps; the steps lift to keep the glyph
	// centered.
	plateLift  = 56.0
	plateX     = 136.0
	plateY     = 332.0
	plateW     = 240.0
	plateH     = 88.0
	plateText  = 0.74 // widest initials fill this share of the plate
	plateFontS = 78.0 // largest initials size
)

// PNG draws the icon at size×size. The art sits inside the maskable safe
// zone, so the same drawing serves as the maskable icon.
func (ic Icon) PNG(size int) ([]byte, error) {
	if size < 16 || size > 2048 {
		return nil, fmt.Errorf("icon size %d out of range", size)
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	t := ic.tile()
	tile, err := parseHex(t.Tile)
	if err != nil {
		return nil, err
	}
	draw.Draw(img, img.Bounds(), &image.Uniform{tile}, image.Point{}, draw.Src)

	c := canvas{img: img, scale: float32(size) / unit}
	fg, err := parseHex(t.Fg)
	if err != nil {
		return nil, err
	}
	step, err := parseHex(t.Step)
	if err != nil {
		return nil, err
	}
	lift := 0.0
	if ic.badged() {
		lift = plateLift
	}
	c.rect(96, 308-lift, 320, 56, fg, 1)
	c.rect(146, 228-lift, 220, 56, fg, 0.72)
	c.rect(196, 148-lift, 120, 56, step, t.StepOpacity)

	if ic.badged() {
		fillHex, textHex := ic.badgeColors()
		fill, err := parseHex(fillHex)
		if err != nil {
			return nil, err
		}
		text, err := parseHex(textHex)
		if err != nil {
			return nil, err
		}
		c.rect(plateX, plateY, plateW, plateH, fill, 1)
		if err := c.text(ic.Initials, plateX+plateW/2, plateY+plateH/2, plateW*plateText, plateFontS, text); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BadgePNG draws the notification badge at size×size: the three bars in
// white on a transparent square. Android masks badges to a silhouette, so
// the full-color icon would read as a white square.
func BadgePNG(size int) ([]byte, error) {
	if size < 16 || size > 512 {
		return nil, fmt.Errorf("badge size %d out of range", size)
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	c := canvas{img: img, scale: float32(size) / unit}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	c.rect(96, 308, 320, 56, white, 1)
	c.rect(146, 228, 220, 56, white, 1)
	c.rect(196, 148, 120, 56, white, 1)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type canvas struct {
	img   *image.RGBA
	scale float32
}

func (c canvas) px(v float64) float32 { return float32(v) * c.scale }

// rect fills an anti-aliased rectangle given in icon units.
func (c canvas) rect(x, y, w, h float64, col color.RGBA, opacity float64) {
	b := c.img.Bounds()
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	x0, y0, x1, y1 := c.px(x), c.px(y), c.px(x+w), c.px(y+h)
	r.MoveTo(x0, y0)
	r.LineTo(x1, y0)
	r.LineTo(x1, y1)
	r.LineTo(x0, y1)
	r.ClosePath()
	src := image.NewUniform(color.NRGBA{R: col.R, G: col.G, B: col.B, A: uint8(opacity*255 + 0.5)})
	r.Draw(c.img, b, src, image.Point{})
}

// text centers s on (cx, cy) in icon units: its cap height centered
// vertically, at most maxW wide and maxSize tall.
func (c canvas) text(s string, cx, cy, maxW, maxSize float64, col color.RGBA) error {
	if s == "" {
		return nil
	}
	f, err := badgeFont()
	if err != nil {
		return err
	}
	size := maxSize
	if w := measure(f, s, 100); w > 0 {
		size = min(maxSize, maxW/w*100)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size * float64(c.scale), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return err
	}
	defer face.Close()
	bounds, advance := font.BoundString(face, s)
	width := float64(advance) / 64
	top, bottom := float64(bounds.Min.Y)/64, float64(bounds.Max.Y)/64
	x := float64(c.px(cx)) - width/2
	y := float64(c.px(cy)) - (top+bottom)/2
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: face, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
	d.DrawString(s)
	return nil
}

// measure is the advance width of s at size (in the same units).
func measure(f *opentype.Font, s string, size float64) float64 {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return 0
	}
	defer face.Close()
	return float64(font.MeasureString(face, s)) / 64
}

func parseHex(s string) (color.RGBA, error) {
	if len(s) != 7 || s[0] != '#' {
		return color.RGBA{}, fmt.Errorf("color %q is not #rrggbb", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.RGBA{}, fmt.Errorf("color %q: %w", s, err)
	}
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, nil
}
