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

// Geometry, in the 512-unit space of apps/web/public/logo.svg.
const (
	unit       = 512.0
	badgeX     = 286.0 // badge square, bottom right
	badgeSize  = 170.0
	badgeRing  = 14.0 // tile-colored ring knocking the badge out of the bars
	badgeText  = 0.74 // widest initials fill this share of the badge
	badgeFontS = 92.0 // largest initials size
	// maskableScale keeps everything inside the maskable safe zone (80%).
	maskableScale = 0.8
)

// PNG draws the icon at size×size. maskable shrinks the artwork into the
// safe zone of a maskable icon; the tile still fills the square.
func (ic Icon) PNG(size int, maskable bool) ([]byte, error) {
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

	scale := float32(size) / unit
	offset := float32(0)
	if maskable {
		offset = float32(size) * (1 - maskableScale) / 2
		scale *= maskableScale
	}
	c := canvas{img: img, scale: scale, offset: offset}
	fg, err := parseHex(t.Fg)
	if err != nil {
		return nil, err
	}
	step, err := parseHex(t.Step)
	if err != nil {
		return nil, err
	}
	stepOpacity := t.StepOpacity
	c.rect(96, 308, 320, 56, fg, 1)
	c.rect(146, 228, 220, 56, fg, 0.72)
	c.rect(196, 148, 120, 56, step, stepOpacity)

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
		c.rect(badgeX-badgeRing, badgeX-badgeRing, badgeSize+2*badgeRing, badgeSize+2*badgeRing, tile, 1)
		c.rect(badgeX, badgeX, badgeSize, badgeSize, fill, 1)
		if err := c.text(ic.Initials, badgeX+badgeSize/2, badgeX+badgeSize/2, badgeSize*badgeText, badgeFontS, text); err != nil {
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
	img    *image.RGBA
	scale  float32
	offset float32
}

func (c canvas) px(v float64) float32 { return c.offset + float32(v)*c.scale }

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
