package api_test

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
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
	e.must("PUT", path, map[string]bool{"automatic": true}, 204, nil)
	e.must("GET", url, nil, 404, nil)
}
