package appicon

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strconv"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// geistBlack is Geist Black (OFL, font/OFL.txt) subset to A-Z and 0-9: the
// badge initials.
//
//go:embed font/geist-black-subset.ttf
var geistBlack []byte

var badgeFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(geistBlack) })

// wideFont draws the project initials geistBlack has no glyph for.
var wideFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(gobold.TTF) })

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

	// A development server's band fills the tile from bandY down, under
	// tighter bars. Its text sits above the band's center, inside the safe
	// zone.
	bandY     = 340.0
	bandTextY = 399.0
	bandTextW = 196.0
	bandFontS = 90.0

	// The rounded icon insets the tile and rounds its corners.
	roundMargin = 24.0
	roundRadius = 104.0
	roundEdge   = 5.0
)

// PNG draws the icon at size×size: an opaque, full-bleed square for the
// systems that cut their own shape (the maskable and Apple touch icons, the
// macOS Dock). The art sits inside the maskable safe zone.
func (ic Icon) PNG(size int) ([]byte, error) {
	if err := checkSize(size); err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	if err := ic.draw(canvas{img: img, scale: float32(size) / unit}); err != nil {
		return nil, err
	}
	return encodePNG(img)
}

// RoundedPNG draws the icon at size×size as a rounded tile on a transparent
// square, for the systems that show an icon as it is (Windows, Linux). A
// faint light edge keeps its shape on a dark panel.
func (ic Icon) RoundedPNG(size int) ([]byte, error) {
	if err := checkSize(size); err != nil {
		return nil, err
	}
	scale := float32(size) / unit
	art := image.NewRGBA(image.Rect(0, 0, size, size))
	const shrink = (unit - 2*roundMargin) / unit
	if err := ic.draw(canvas{img: art, scale: scale * shrink, origin: roundMargin * scale}); err != nil {
		return nil, err
	}
	tile := roundedMask(size, scale, roundMargin, roundRadius)
	dst := image.NewRGBA(art.Bounds())
	draw.DrawMask(dst, dst.Bounds(), art, image.Point{}, tile, image.Point{}, draw.Src)
	edge := roundedMask(size, scale, roundMargin+roundEdge, roundRadius-roundEdge)
	for i, a := range tile.Pix {
		edge.Pix[i] = uint8(float64(a-min(a, edge.Pix[i]))*0.16 + 0.5)
	}
	draw.DrawMask(dst, dst.Bounds(), image.White, image.Point{}, edge, image.Point{}, draw.Over)
	return encodePNG(dst)
}

// FaviconPNG draws the idle tab icon (FaviconSVG) at size×size.
func (ic Icon) FaviconPNG(size int) ([]byte, error) {
	if err := checkSize(size); err != nil {
		return nil, err
	}
	scale := float32(size) / 16
	art := image.NewRGBA(image.Rect(0, 0, size, size))
	tile, err := parseHex(ic.tile().Tile)
	if err != nil {
		return nil, err
	}
	draw.Draw(art, art.Bounds(), &image.Uniform{tile}, image.Point{}, draw.Src)
	if err := (canvas{img: art, scale: scale}).rects(ic.faviconRects()); err != nil {
		return nil, err
	}
	dst := image.NewRGBA(art.Bounds())
	draw.DrawMask(dst, dst.Bounds(), art, image.Point{}, roundedMask(size, scale, 0, 3.5), image.Point{}, draw.Src)
	return encodePNG(dst)
}

// faviconSizes are the images in FaviconICO.
var faviconSizes = []int{16, 32, 48}

// FaviconICO is the idle tab icon for what asks for /favicon.ico: older
// browsers, bookmarks, feed readers.
func (ic Icon) FaviconICO() ([]byte, error) {
	var dir, images bytes.Buffer
	le := binary.LittleEndian
	dir.Write(le.AppendUint16(le.AppendUint16([]byte{0, 0}, 1), uint16(len(faviconSizes))))
	offset := 6 + 16*len(faviconSizes)
	for _, size := range faviconSizes {
		b, err := ic.FaviconPNG(size)
		if err != nil {
			return nil, err
		}
		entry := []byte{byte(size), byte(size), 0, 0, 1, 0, 32, 0}
		entry = le.AppendUint32(entry, uint32(len(b)))
		dir.Write(le.AppendUint32(entry, uint32(offset+images.Len())))
		images.Write(b)
	}
	return append(dir.Bytes(), images.Bytes()...), nil
}

// draw draws the full-bleed icon over c.
func (ic Icon) draw(c canvas) error {
	t := ic.tile()
	tile, err := parseHex(t.Tile)
	if err != nil {
		return err
	}
	draw.Draw(c.img, c.img.Bounds(), &image.Uniform{tile}, image.Point{}, draw.Src)
	fillHex, textHex := ic.badgeColors()
	text, err := parseHex(textHex)
	if err != nil {
		return err
	}
	bars := func(bottom, pitch, h float64) []rect {
		return []rect{
			{96, bottom, 320, h, t.Fg, 1},
			{146, bottom - pitch, 220, h, t.Fg, 0.72},
			{196, bottom - 2*pitch, 120, h, t.Step, t.StepOpacity},
		}
	}
	switch {
	case ic.Dev:
		// The band runs past the tile, so a rounded cut never shows a seam.
		if err := c.rects(append(bars(248, 68, 48), rect{-unit, bandY, 3 * unit, unit, t.Fg, 1})); err != nil {
			return err
		}
		return c.text(ic.Initials, unit/2, bandTextY, bandTextW, bandFontS, text)
	case ic.plated():
		if err := c.rects(append(bars(308-plateLift, 80, 56), rect{plateX, plateY, plateW, plateH, fillHex, 1})); err != nil {
			return err
		}
		return c.text(ic.Initials, plateX+plateW/2, plateY+plateH/2, plateW*plateText, plateFontS, text)
	default:
		return c.rects(bars(308, 80, 56))
	}
}

func checkSize(size int) error {
	if size < 16 || size > 2048 {
		return fmt.Errorf("icon size %d out of range", size)
	}
	return nil
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// roundedMask is an anti-aliased rounded square filling size×size but for
// margin, with corners of radius, both in units of scale pixels.
func roundedMask(size int, scale float32, margin, radius float64) *image.Alpha {
	lo, hi := float32(margin)*scale, float32(size)-float32(margin)*scale
	q := float32(radius) * scale
	k := q * (1 - 0.5522847) // a circle's cubic control point
	r := vector.NewRasterizer(size, size)
	r.MoveTo(lo+q, lo)
	r.LineTo(hi-q, lo)
	r.CubeTo(hi-k, lo, hi, lo+k, hi, lo+q)
	r.LineTo(hi, hi-q)
	r.CubeTo(hi, hi-k, hi-k, hi, hi-q, hi)
	r.LineTo(lo+q, hi)
	r.CubeTo(lo+k, hi, lo, hi-k, lo, hi-q)
	r.LineTo(lo, lo+q)
	r.CubeTo(lo, lo+k, lo+k, lo, lo+q, lo)
	r.ClosePath()
	mask := image.NewAlpha(image.Rect(0, 0, size, size))
	r.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	return mask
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

// InitialsPNG draws a project's initials on its color (a Palette id) at
// size×size, as the app's ProjectIcon does. It fails when no font has every
// glyph.
func InitialsPNG(initials, colorID string, size int) ([]byte, error) {
	sw, ok := swatch(colorID)
	if !ok || initials == "" {
		return nil, fmt.Errorf("no icon for %q on %q", initials, colorID)
	}
	f, err := initialsFont(initials)
	if err != nil {
		return nil, err
	}
	tile, err := parseHex(sw.Tile)
	if err != nil {
		return nil, err
	}
	fg, err := parseHex(sw.Fg)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{tile}, image.Point{}, draw.Src)
	c := canvas{img: img, scale: float32(size) / unit}
	if err := c.textIn(f, initials, unit/2, unit/2, unit*0.7, unit*0.58, fg); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// initialsFont is the first font with a glyph for every character of s.
func initialsFont(s string) (*opentype.Font, error) {
	for _, load := range []func() (*opentype.Font, error){badgeFont, wideFont} {
		f, err := load()
		if err != nil {
			return nil, err
		}
		var b sfnt.Buffer
		covered := true
		for _, r := range s {
			if i, err := f.GlyphIndex(&b, r); err != nil || i == 0 {
				covered = false
			}
		}
		if covered {
			return f, nil
		}
	}
	return nil, fmt.Errorf("no glyphs for %q", s)
}

// canvas draws in units of scale pixels from origin (pixels, both axes).
type canvas struct {
	img    *image.RGBA
	scale  float32
	origin float32
}

func (c canvas) px(v float64) float32 { return float32(v)*c.scale + c.origin }

func (c canvas) rects(rs []rect) error {
	for _, r := range rs {
		fill, err := parseHex(r.fill)
		if err != nil {
			return err
		}
		c.rect(r.x, r.y, r.w, r.h, fill, r.opacity)
	}
	return nil
}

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
	return c.textIn(f, s, cx, cy, maxW, maxSize, col)
}

func (c canvas) textIn(f *opentype.Font, s string, cx, cy, maxW, maxSize float64, col color.RGBA) error {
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
