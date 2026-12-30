package api

import (
	"bytes"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"mime"
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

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
