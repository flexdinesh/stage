package appicon

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

// A development server never looks like a stable one: a stored choice
// changes neither its icon nor its name.
func TestDevServerKeepsItsIcon(t *testing.T) {
	stored := Settings{Style: StyleBadge, Color: "teal", Initials: "AC"}
	dev, plain := Resolve(stored, "devbox", true), Resolve(Settings{Style: StyleDefault}, "", true)
	if dev != plain {
		t.Fatalf("stored choice draws %+v, want %+v", dev, plain)
	}
	dev.Suffix = "devbox"
	if got := dev.Name(); got != "Stage Dev · devbox" {
		t.Fatalf("name %q", got)
	}
	if stable := Resolve(stored, "devbox", false); stable.Swatch.ID != "teal" || stable.Name() != "Stage" {
		t.Fatalf("stable server draws %+v named %q", stable, stable.Name())
	}
}

// Systems that cut their own shape need opaque corners; the others show the
// file as it is, so its corners are clear.
func TestIconCorners(t *testing.T) {
	ic := Resolve(Settings{}, "", false)
	for path, opaque := range map[string]bool{
		"/icons/icon-192.png": false, "/icons/icon-512.png": false,
		"/icons/icon-maskable-512.png": true, "/icons/apple-touch-icon.png": true,
	} {
		b, err := pngs[path](ic)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); (a == 0xffff) != opaque || (a == 0) == opaque {
			t.Errorf("%s corner alpha %#x, want opaque %v", path, a, opaque)
		}
	}
}

func TestFaviconICO(t *testing.T) {
	b, err := Resolve(Settings{}, "", false).FaviconICO()
	if err != nil {
		t.Fatal(err)
	}
	for i, size := range faviconSizes {
		entry := b[6+16*i:]
		n, at := binary.LittleEndian.Uint32(entry[8:]), binary.LittleEndian.Uint32(entry[12:])
		cfg, err := png.DecodeConfig(bytes.NewReader(b[at : at+n]))
		if err != nil || cfg.Width != size || int(entry[0]) != size {
			t.Errorf("image %d: %v, %d wide, entry says %d, want %d", i, err, cfg.Width, entry[0], size)
		}
	}
}
