package api

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"mime"
	"net/http"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/flexdinesh/stage/server/internal/appicon"
	"github.com/flexdinesh/stage/server/internal/db"
)

// Use the authenticated JSON transport on both hosts. Even a discovered SVG
// is only data for an img, never served as a navigable document.
func (s *server) projectIconImage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	data, err := s.Store.ProjectIconImage(r.Context(), id, r.PathValue("key"))
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"image": data})
	return nil
}

// projectIconPNG is the icon as the app shows it, for a system notification's
// content art: those take only a bitmap, so initials are drawn, and stand in
// for artwork Go cannot decode (SVG, ICO). 404 when the initials have no
// glyph: the notification then goes without.
func (s *server) projectIconPNG(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	icon, err := s.Store.ProjectIcon(r.Context(), id)
	if err != nil {
		return err
	}
	const size = 192
	data, err := iconArtwork(icon.Image, size)
	if err != nil {
		if data, err = appicon.InitialsPNG(icon.Initials, icon.Color, size); err != nil {
			return db.ErrNotFound
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
	return nil
}

// iconArtwork fits a data URL's bitmap in a white square, as the app does.
func iconArtwork(dataURL string, size int) ([]byte, error) {
	_, payload, _ := strings.Cut(dataURL, ",")
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, err
	}
	// Discovered artwork is small in bytes, not necessarily in pixels.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	side := max(cfg.Width, cfg.Height)
	if min(cfg.Width, cfg.Height) < 1 || side > 1024 {
		return nil, image.ErrFormat
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	fit := image.Pt(max(1, cfg.Width*size/side), max(1, cfg.Height*size/side))
	at := image.Pt((size-fit.X)/2, (size-fit.Y)/2)
	draw.CatmullRom.Scale(dst, image.Rectangle{Min: at, Max: at.Add(fit)}, src, src.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *server) setProjectIcon(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Automatic bool   `json:"automatic"`
		Initials  string `json:"initials"`
		Color     string `json:"color"`
	}
	var thumbnail []byte
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media == "multipart/form-data" {
		thumbnail, err = iconThumbnail(w, r)
		if err != nil {
			return err
		}
	} else {
		if err := decodeStrict(r, &in); err != nil {
			return err
		}
		if in.Automatic != (in.Initials == "" && in.Color == "") {
			return db.Invalid("choose automatic or supply initials and color")
		}
	}
	if err := s.Store.SetProjectIcon(r.Context(), id, in.Initials, in.Color, thumbnail); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Bound the decoded size before allocation. Keep only a static thumbnail,
// without upload metadata, and preserve the aspect ratio and transparency.
func iconThumbnail(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	const maxSize = 5 << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxSize+64<<10)
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, db.Invalid("choose an image file up to 5 MB")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil || len(raw) > maxSize {
		return nil, db.Invalid("choose an image up to 5 MB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") {
		return nil, db.Invalid("choose a PNG, JPEG or WebP image")
	}
	side := max(cfg.Width, cfg.Height)
	if min(cfg.Width, cfg.Height) < 1 || side > 4096 {
		return nil, db.Invalid("choose an image up to 4096 pixels per side")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, db.Invalid("could not read this image; choose another file")
	}
	if side > 96 {
		dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*96/side), max(1, cfg.Height*96/side)))
		draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
