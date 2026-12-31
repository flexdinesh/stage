package api_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

func TestProjectIconUpload(t *testing.T) {
	e := newEnv(t)
	id := e.project("/src/icons").ID
	path := fmt.Sprintf("/api/projects/%d/icon", id)
	upload := func(data []byte, want int) {
		t.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		f, err := m.CreateFormFile("file", "icon.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("PUT", path, &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("upload: got %d, want %d: %s", rec.Code, want, rec.Body.String())
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 256, 128))); err != nil {
		t.Fatal(err)
	}
	upload(raw.Bytes(), 204)
	upload([]byte("<svg/>"), 400)
	upload(raw.Bytes()[:40], 400)
	upload(append(raw.Bytes(), make([]byte, 5<<20)...), 400)
	e.must("PUT", path, map[string]string{"initials": "ABC", "color": "teal"}, 400, nil)
	e.must("PUT", path, map[string]bool{}, 400, nil)
	var group db.ProjectGroup
	e.must("GET", fmt.Sprintf("/api/project-groups/%d", id), nil, 200, &group)
	if group.Icon == nil || group.Icon.ImageKey == "" {
		t.Fatal("failed replacement lost the uploaded icon")
	}
	url := path + "/" + group.Icon.ImageKey
	var reply struct{ Image string }
	e.must("GET", url, nil, 200, &reply)
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(reply.Image, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil || img.Bounds().Size() != image.Pt(96, 48) {
		t.Fatalf("expected 96x48 thumbnail: %v", err)
	}
	// A system notification's art: the image on white, then initials (an
	// uploaded transparent PNG shows white, the teal tile its color).
	art := func() image.Image {
		t.Helper()
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, httptest.NewRequest("GET", path+".png", nil))
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("icon.png: %d %s", rec.Code, rec.Header())
		}
		img, err := png.Decode(rec.Body)
		if err != nil || img.Bounds().Size() != image.Pt(192, 192) {
			t.Fatalf("icon.png: %v", err)
		}
		return img
	}
	corner := func(img image.Image) color.Color { return color.RGBAModel.Convert(img.At(0, 0)) }
	if got := corner(art()); got != (color.RGBA{255, 255, 255, 255}) {
		t.Fatalf("image art corner = %v, want white", got)
	}
	e.must("PUT", path, map[string]string{"initials": "ÉB", "color": "teal"}, 204, nil)
	if got := corner(art()); got != (color.RGBA{0x0f, 0x76, 0x6e, 255}) {
		t.Fatalf("initials art corner = %v, want teal", got)
	}
	e.must("PUT", path, map[string]string{"initials": "界", "color": "teal"}, 204, nil)
	e.must("GET", path+".png", nil, 404, nil)
	e.must("PUT", path, map[string]bool{"automatic": true}, 204, nil)
	art() // the first letter
	e.must("GET", url, nil, 404, nil)
}
