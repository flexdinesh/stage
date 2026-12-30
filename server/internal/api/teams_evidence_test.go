package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
)

// alicePNG sniffs as image/png; its tail is the sentinel no refusal may carry.
var alicePNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDRalice-sentinel")

// raw serves one request and returns the recorder (headers and bytes).
func (te *teamsEnv) raw(t *testing.T, method, path, cookie string, body []byte, contentType string, headers ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, notificationOrigin+path, bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:32101"
	if method != http.MethodGet {
		req.Header.Set("Origin", notificationOrigin)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.AddCookie(&http.Cookie{Name: "stage_session", Value: cookie})
	for _, h := range headers {
		req.Header.Add(h[0], h[1])
	}
	w := httptest.NewRecorder()
	te.h.ServeHTTP(w, req)
	return w
}

// upload posts one image as cookie's staged upload and returns its id.
func (te *teamsEnv) upload(t *testing.T, cookie string) int64 {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "secret.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(alicePNG)
	_ = mw.Close()
	w := te.raw(t, "POST", "/api/uploads", cookie, buf.Bytes(), mw.FormDataContentType())
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var out struct{ ID int64 }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.ID
}

// wantSentinelFree: a refusal body names none of the hidden values.
func wantSentinelFree(t *testing.T, label string, body map[string]any, sentinels ...string) {
	t.Helper()
	text := fmt.Sprint(body)
	for _, s := range sentinels {
		if strings.Contains(text, s) {
			t.Fatalf("%s: refusal discloses %q: %s", label, s, text)
		}
	}
}

// Evidence and references over REST on a Teams server (docs/api.md
// "Evidence and references", #897): journals, images and references follow
// the visibility of the work they belong to; refusals look like absent IDs
// and disclose nothing.
func TestTeamsEvidence(t *testing.T) {
	te := newTeamsEnv(t)
	owner := te.owner.Token.Reveal()
	invite := fmt.Sprintf("/api/teams/%d/invitations", te.def)
	aliceResult := te.member(t, owner, invite, "alice@example.test", "member")
	alice, carol := aliceResult.Token.Reveal(), te.member(t, owner, invite, "carol@example.test", "member").Token.Reveal()
	p, err := te.store.InsertProject(t.Context(), db.Project{Title: "Work"})
	p = mustValue(t, p, err)
	newTask := func(cookie, extra string) map[string]any {
		t.Helper()
		return te.do(t, call{method: "POST", path: "/api/tasks", cookie: cookie,
			body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p"%s}`, p.ID, extra)}, 201, nil)
	}
	path := func(format string, a ...any) string { return fmt.Sprintf(format, a...) }
	secret := newTask(alice, `,"visibility":"private","title":"zeta secret"`)
	shared := newTask(carol, "")

	// Journals.
	entry := te.do(t, call{method: "POST", path: path("/api/tasks/%v/journal", secret["id"]), cookie: alice,
		body: `{"text":"zeta secret note","requestId":"a-1"}`}, 201, nil)
	for _, c := range []call{
		{method: "GET", path: path("/api/journal/%v", entry["id"])},
		{method: "GET", path: path("/api/tasks/%v/journal", secret["id"])},
		{method: "POST", path: path("/api/tasks/%v/journal", secret["id"]), body: `{"text":"zeta secret note","requestId":"a-1"}`},
		{method: "POST", path: path("/api/tasks/%v/journal", shared["id"]), body: fmt.Sprintf(`{"text":"x","requestId":"c-1","sourceTaskId":%v}`, secret["id"])},
	} {
		c.cookie = carol
		wantSentinelFree(t, c.method+" "+c.path, te.do(t, c, 404, nil), "zeta", "secret")
	}
	te.do(t, call{method: "GET", path: path("/api/journal/%v", entry["id"]), cookie: alice}, 200, nil)
	// A note never cites work with a narrower audience, even by its owner.
	te.do(t, call{method: "POST", path: path("/api/tasks/%v/journal", shared["id"]), cookie: alice,
		body: fmt.Sprintf(`{"text":"x","requestId":"a-2","sourceTaskId":%v}`, secret["id"])}, 409, nil)

	// References: bare IDs resolve in the bound team only, qualified links
	// only in their own team, malformed qualifiers never fall back.
	ref := func(cookie, r string, want int) map[string]any {
		t.Helper()
		return te.do(t, call{method: "GET", path: "/api/refs/resolve?ref=" + url.QueryEscape(r), cookie: cookie}, want, nil)
	}
	if got := ref(alice, path("#%v", secret["id"]), 200); got["taskId"] != secret["id"] {
		t.Fatalf("owner resolves #id: %v", got)
	}
	ref(alice, path("/t/%d/tasks/%v", te.def, secret["id"]), 200)
	ref(alice, path("http://phone.lan/t/%d/tasks/%v?entry=%v", te.def, secret["id"], entry["id"]), 200)
	for label, r := range map[string]string{
		"bare id":         path("#%v", secret["id"]),
		"web link":        path("/tasks/%v", secret["id"]),
		"qualified link":  path("/t/%d/tasks/%v", te.def, secret["id"]),
		"journal link":    path("/tasks/%v?entry=%v", secret["id"], entry["id"]),
		"guessed entry":   path("/tasks/%v?entry=%v", shared["id"], entry["id"]),
		"unowned session": "/connections/1/sessions/nobody",
	} {
		wantSentinelFree(t, "carol "+label, ref(carol, r, 404), "zeta", "secret")
	}
	// A link copied in another (or a stale) team fails before any lookup.
	wantSentinelFree(t, "foreign team", ref(alice, path("/t/%d/tasks/%v", te.def+99, shared["id"]), 404), "zeta")
	ref(alice, path("stage://t/%d/tasks/%v", te.def+99, shared["id"]), 404)
	ref(alice, "/t/x/tasks/1", 400)
	ref(alice, "stage://t/0/tasks/1", 400)

	// Images: staged uploads are the uploader's; attached ones follow the task.
	staged := te.upload(t, alice)
	got := te.raw(t, "GET", path("/api/attachments/%d", staged), alice, nil, "")
	if got.Code != 200 || got.Header().Get("Content-Type") != "image/png" || got.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("uploader download: %d %v", got.Code, got.Header())
	}
	wantNoImage := func(label string, w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code || strings.HasPrefix(w.Header().Get("Content-Type"), "image/") || w.Header().Get("Content-Length") == fmt.Sprint(len(alicePNG)) || bytes.Contains(w.Body.Bytes(), []byte("alice-sentinel")) {
			t.Fatalf("%s: %d %v %q", label, w.Code, w.Header(), w.Body)
		}
	}
	wantNoImage("carol downloads a staged image", te.raw(t, "GET", path("/api/attachments/%d?teamId=%d", staged, te.def), carol, nil, ""), 404)
	wantNoImage("carol deletes it", te.raw(t, "DELETE", path("/api/attachments/%d", staged), carol, nil, ""), 404)
	te.do(t, call{method: "POST", path: "/api/tasks", cookie: carol,
		body: fmt.Sprintf(`{"projectId":%d,"title":"t","prompt":"p","attachmentIds":[%d]}`, p.ID, staged)}, 400, nil)
	withImage := newTask(alice, fmt.Sprintf(`,"visibility":"private","attachmentIds":[%d]`, staged))
	wantNoImage("carol downloads a private task's image", te.raw(t, "GET", path("/api/attachments/%d", staged), carol, nil, ""), 404)
	_ = withImage
	// Removed from the team: the same download carries no image.
	again := te.upload(t, alice)
	te.do(t, call{method: "DELETE", path: path("/api/teams/%d/members/%d", te.def, aliceResult.Account.ID), cookie: owner}, 204, nil)
	wantNoImage("removed uploader", te.raw(t, "GET", path("/api/attachments/%d?teamId=%d", again, te.def), alice, nil, ""), 403)
	wantNoImage("removed uploader, header", te.raw(t, "GET", path("/api/attachments/%d", again), alice, nil, "", team(te.def)), 403)
}

// Personal mode resolves references in its implicit default team: an
// unqualified or default-team reference resolves, another team's is absent.
func TestPersonalEvidenceRefs(t *testing.T) {
	e := newEnv(t)
	def := defaultTeam(t, e)
	p, err := e.store.InsertProject(t.Context(), db.Project{Title: "Work"})
	p = mustValue(t, p, err)
	task, err := e.store.CreateTask(t.Context(), db.NewTask{ProjectID: p.ID, Title: "t", Prompt: "p"})
	task = mustValue(t, task, err)
	for _, r := range []string{fmt.Sprintf("/t/%d/tasks/%d", def, task.ID), fmt.Sprintf("/tasks/%d", task.ID)} {
		var out struct{ TaskID *int64 }
		e.must("GET", "/api/refs/resolve?ref="+url.QueryEscape(r), nil, 200, &out)
		if out.TaskID == nil || *out.TaskID != task.ID {
			t.Fatalf("%s resolved %v", r, out.TaskID)
		}
	}
	e.must("GET", "/api/refs/resolve?ref="+url.QueryEscape(fmt.Sprintf("/t/%d/tasks/%d", def+100, task.ID)), nil, 404, nil)
	e.must("GET", "/api/refs/resolve?ref="+url.QueryEscape("/t/x/tasks/1"), nil, 400, nil)
}
