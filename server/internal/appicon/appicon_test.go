package appicon

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInitials(t *testing.T) {
	for label, want := range map[string]string{
		"controlbox":    "CO",
		"stage-dev":     "SD",
		"nas":           "NAS",
		"my mac mini":   "MM",
		"db1":           "DB1",
		"":              "S",
		"---":           "S",
		"Dee's MacBook": "DM",
		"x":             "X",
	} {
		if got := Initials(label); got != want {
			t.Errorf("Initials(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestNormalize(t *testing.T) {
	s, err := Settings{Style: StyleBadge, Color: "teal", Initials: " ab1 "}.Normalize()
	if err != nil || s.Initials != "AB1" {
		t.Fatalf("Normalize = %+v, %v", s, err)
	}
	for _, bad := range []Settings{
		{Style: "round", Color: "teal"},
		{Style: StyleTile, Color: "pink"},
		{Style: StyleBadge, Color: "teal", Initials: "ABCD"},
		{Style: StyleBadge, Color: "teal", Initials: "A-B"},
		{Style: StyleBadge, Color: "teal", Initials: "É"},
	} {
		if _, err := bad.Normalize(); err == nil {
			t.Errorf("Normalize(%+v) accepted", bad)
		}
	}
}

func TestResolve(t *testing.T) {
	def := Resolve(Settings{Style: StyleDefault, Color: "teal"}, "controlbox", false)
	if def.Customized || def.Name() != "Stage" || def.Swatch.ID != "ink" || def.Initials != "" {
		t.Errorf("default = %+v", def)
	}
	dev := Resolve(Settings{Style: StyleDefault}, "controlbox", true)
	if dev.Customized || dev.Name() != "Stage" || dev.Swatch.ID != "lemon" || dev.Initials != "DEV" || dev.Style != StyleTileBadge {
		t.Errorf("dev default = %+v", dev)
	}
	tile := Resolve(Settings{Style: StyleTile, Color: "teal", Initials: "XY"}, " controlbox ", true)
	// A customized icon no longer names the machine.
	if !tile.Customized || tile.Name() != "Stage" || tile.Initials != "" {
		t.Errorf("tile = %+v (%s)", tile, tile.Name())
	}
	badge := Resolve(Settings{Style: StyleBadge, Color: "cobalt"}, "studio", false)
	if badge.Initials != "ST" {
		t.Errorf("badge initials = %q, want auto ST", badge.Initials)
	}
	own := Resolve(Settings{Style: StyleTileBadge, Color: "violet", Initials: "NAS"}, "studio", false)
	if own.Initials != "NAS" {
		t.Errorf("own initials = %q", own.Initials)
	}
	if badge.Version() == own.Version() || badge.Version() != Resolve(Settings{Style: StyleBadge, Color: "cobalt"}, "studio", false).Version() {
		t.Error("version must follow the drawing and be stable")
	}
	named := tile
	named.Suffix = "work"
	if named.Name() != "Stage · work" || named.Version() == tile.Version() {
		t.Errorf("a suffix names the app and changes the version: %q", named.Name())
	}
	plain := Resolve(Settings{Style: StyleDefault}, "controlbox", false)
	plain.Suffix = "work"
	if plain.Name() != "Stage · work" {
		t.Errorf("default icon with a suffix = %q", plain.Name())
	}
}

func TestNormalizeSuffix(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"   ":                    "",
		" work ":                 "work",
		"dee's   mac\tmini":      "dee's mac mini",
		"stage.local.deebox.xyz": "stage.local.deebox.xyz",
		strings.Repeat("é", 32):  strings.Repeat("é", 32),
	} {
		if got, err := NormalizeSuffix(in); err != nil || got != want {
			t.Errorf("NormalizeSuffix(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{strings.Repeat("x", 33), "a\x00b", "bell\a"} {
		if _, err := NormalizeSuffix(bad); err == nil {
			t.Errorf("NormalizeSuffix(%q) accepted", bad)
		}
	}
}

func TestPNG(t *testing.T) {
	for _, ic := range []Icon{
		Resolve(Settings{Style: StyleDefault}, "a", false),
		Resolve(Settings{Style: StyleDefault}, "a", true),
		Resolve(Settings{Style: StyleBadge, Color: "ink"}, "studio", false),
		Resolve(Settings{Style: StyleTileBadge, Color: "paper", Initials: "W"}, "studio", false),
	} {
		for _, size := range []int{180, 192, 512} {
			for _, maskable := range []bool{false, true} {
				b, err := ic.PNG(size, maskable)
				if err != nil {
					t.Fatal(err)
				}
				img, err := png.Decode(bytes.NewReader(b))
				if err != nil {
					t.Fatal(err)
				}
				if got := img.Bounds().Dx(); got != size || img.Bounds().Dy() != size {
					t.Fatalf("size %d drew %v", size, img.Bounds())
				}
				// The tile fills every corner, maskable or not.
				r, g, bl, _ := img.At(0, size-1).RGBA()
				want, _ := parseHex(ic.tile().Tile)
				if uint8(r>>8) != want.R || uint8(g>>8) != want.G || uint8(bl>>8) != want.B {
					t.Fatalf("corner is not the tile color")
				}
			}
		}
	}
	if _, err := Resolve(Settings{}, "", false).PNG(4, false); err == nil {
		t.Error("accepted a tiny size")
	}
}

func TestBadgePNG(t *testing.T) {
	b, err := BadgePNG(96)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 96 {
		t.Fatalf("badge drew %v", img.Bounds())
	}
	// Transparent corner, opaque white bottom bar: a silhouette Android can mask.
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Errorf("corner alpha = %d", a)
	}
	if r, g, bl, a := img.At(48, 64).RGBA(); r>>8 != 255 || g>>8 != 255 || bl>>8 != 255 || a>>8 != 255 {
		t.Errorf("bar pixel = %d %d %d %d", r>>8, g>>8, bl>>8, a>>8)
	}
	if _, err := BadgePNG(4); err == nil {
		t.Error("accepted a tiny size")
	}
}

func TestFavicon(t *testing.T) {
	def := Resolve(Settings{Style: StyleDefault}, "", false)
	if got := string(def.FaviconSVG(false)); !strings.Contains(got, `fill="#0b0d14"`) || strings.Contains(got, "#e3c341") {
		t.Errorf("idle favicon = %s", got)
	}
	if got := string(def.FaviconSVG(true)); !strings.Contains(got, `fill="#e3c341"`) {
		t.Errorf("need favicon has no yellow step: %s", got)
	}
	// A light tile gives way to ink while anything needs input.
	dev := Resolve(Settings{Style: StyleDefault}, "", true)
	if got := string(dev.FaviconSVG(false)); !strings.HasPrefix(strings.SplitN(got, "<rect", 3)[1], ` width="16" height="16" fill="#f8e05e"`) {
		t.Errorf("dev idle favicon tile = %s", got)
	}
	if got := string(dev.FaviconSVG(true)); !strings.Contains(got, `height="16" fill="#0b0d14"`) || !strings.Contains(got, "#e3c341") {
		t.Errorf("dev need favicon = %s", got)
	}
}

func TestHandler(t *testing.T) {
	ic := Resolve(Settings{Style: StyleTile, Color: "teal"}, "controlbox", false)
	ic.Suffix = "work"
	h := Handler(func(context.Context) (Icon, error) { return ic, nil })
	for _, p := range Paths {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" || rec.Header().Get("ETag") != `"`+ic.Version()+`"` {
			t.Fatalf("%s: %d %v", p, rec.Code, rec.Header())
		}
		again := httptest.NewRequest(http.MethodGet, p, nil)
		again.Header.Set("If-None-Match", `"`+ic.Version()+`"`)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, again)
		if rec.Code != http.StatusNotModified {
			t.Fatalf("%s revalidated %d", p, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	var m struct {
		ID            string `json:"id"`
		LaunchHandler struct {
			ClientMode []string `json:"client_mode"`
		} `json:"launch_handler"`
		Name  string `json:"name"`
		Icons []struct {
			Src string `json:"src"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.ID != "/" || len(m.LaunchHandler.ClientMode) == 0 || m.LaunchHandler.ClientMode[0] != "navigate-existing" {
		t.Errorf("manifest id/launch_handler = %+v", m)
	}
	if m.Name != "Stage · work" || len(m.Icons) != 3 || !strings.HasSuffix(m.Icons[0].Src, "?v="+ic.Version()) {
		t.Errorf("manifest = %+v", m)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("manifest type %q", ct)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/favicon.svg", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST = %d", rec.Code)
	}
}
