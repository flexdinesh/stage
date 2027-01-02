package skills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/skillpack"
)

const (
	one = "1111111111111111111111111111111111111111"
	two = "2222222222222222222222222222222222222222"
)

// fake answers as GitHub, by URL. No test reaches the network.
type fake map[string]*http.Response

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) {
	res, ok := f[r.URL.String()]
	if !ok {
		res = answer(http.StatusNotFound, nil)
	}
	res.Request = r
	return res, nil
}

func answer(status int, body []byte, headers ...string) *http.Response {
	h := http.Header{}
	for i := 0; i < len(headers); i += 2 {
		h.Set(headers[i], headers[i+1])
	}
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Header: h, Body: io.NopCloser(bytes.NewReader(body))}
}

func skillText(name string) string {
	return "---\nname: " + name + "\ndescription: what it does\n---\nbody\n"
}

// repo packs entries as GitHub does.
func repo(t *testing.T, commit string, entries ...tar.Header) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, h := range append([]tar.Header{{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": commit}}, {Typeflag: tar.TypeDir, Name: "skills-1/"}}, entries...) {
		body := h.PAXRecords["body"]
		if body != "" {
			h.PAXRecords = nil
			h.Size = int64(len(body))
		}
		if h.Mode == 0 && h.Typeflag != tar.TypeXGlobalHeader {
			h.Mode = 0o644
		}
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func file(name, body string) tar.Header {
	return tar.Header{Typeflag: tar.TypeReg, Name: "skills-1/" + name, PAXRecords: map[string]string{"body": body}}
}

const download = "https://codeload.github.com/acme/skills/tar.gz/"

func open(t *testing.T, pack []byte) (*archive, error) {
	t.Helper()
	a, err := newGitHub(fake{download + one: answer(200, pack)}).archive(t.Context(), "acme/skills", one)
	if err == nil {
		t.Cleanup(a.Close)
	}
	return a, err
}

// TestHostileArchives: an archive that could write outside its folder or fill
// the disk is refused, and a skill with such a file can't be added.
func TestHostileArchives(t *testing.T) {
	good := file("good/SKILL.md", skillText("good"))
	for name, h := range map[string]tar.Header{
		"absolute":       {Typeflag: tar.TypeReg, Name: "/etc/passwd"},
		"parent":         {Typeflag: tar.TypeReg, Name: "skills-1/../../x"},
		"parent in name": {Typeflag: tar.TypeReg, Name: "skills-1/good/../../../x"},
		"second top":     {Typeflag: tar.TypeReg, Name: "other/x"},
	} {
		if _, err := open(t, repo(t, one, good, h)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := open(t, repo(t, two, good)); err == nil {
		t.Error("accepted another commit")
	}
	if _, err := open(t, []byte("not an archive")); err == nil {
		t.Error("accepted bytes that are no archive")
	}
	many := make([]tar.Header, maxEntries+1)
	for i := range many {
		many[i] = tar.Header{Typeflag: tar.TypeReg, Name: fmt.Sprintf("skills-1/%d", i)}
	}
	if _, err := open(t, repo(t, one, many...)); err == nil {
		t.Error("accepted too many files")
	}
	var bomb bytes.Buffer
	z := gzip.NewWriter(&bomb)
	w := tar.NewWriter(z)
	if err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "skills-1/zeros", Size: maxUnpacked + 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(w, zeros{}, maxUnpacked+1); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := open(t, bomb.Bytes()); err == nil {
		t.Error("accepted an archive that unpacks to too much")
	}

	for name, h := range map[string][]tar.Header{
		"link":         {{Typeflag: tar.TypeSymlink, Name: "skills-1/bad/x", Linkname: "/etc/passwd"}},
		"hard link":    {{Typeflag: tar.TypeLink, Name: "skills-1/bad/x", Linkname: "skills-1/good/SKILL.md"}},
		"device":       {{Typeflag: tar.TypeChar, Name: "skills-1/bad/x"}},
		"case":         {file("bad/a.md", "a"), file("bad/A.md", "b")},
		"case, folder": {file("bad/lib/a.md", "a"), file("bad/LIB/b.md", "b")},
		"composed":     {file("bad/\u00e9.md", "a"), file("bad/e\u0301.md", "b")},
		"long path":    {file("bad/"+strings.Repeat("x/", 200)+"x", "a")},
		"control":      {file("bad/a\nb", "a")},
		"too large":    {file("bad/x", strings.Repeat("x", skillpack.MaxBytes))},
	} {
		a, err := open(t, repo(t, one, append(h, good, file("bad/SKILL.md", skillText("bad")))...))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		found := a.skills("")
		if len(found) != 2 || found[0].Name != "bad" || found[0].Problem == "" || found[1].Problem != "" {
			t.Errorf("%s: %+v", name, found)
		}
		if _, err := addable(a, "acme/skills", "bad"); err == nil {
			t.Errorf("%s: can be added", name)
		}
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }

// TestFind: only valid skills are listed, under the names they may have.
func TestFind(t *testing.T) {
	a, err := open(t, repo(t, one,
		file("SKILL.md", "---\nname: whole\ndescription: >-\n  two\n  lines\n---\n"),
		file("a/SKILL.md", skillText("../../etc")),
		file("b/SKILL.md", skillText("Upper")),
		file("c/SKILL.md", "no front matter"),
		file("d/SKILL.md", "---\nname: d\n---\n"),
		file("e/SKILL.md", skillText("stage")),
		file("f/skills/x/SKILL.md", skillText("x")),
		file("f/skills/x/run.sh", "run"),
	))
	if err != nil {
		t.Fatal(err)
	}
	found := a.skills("")
	if len(found) != 3 || found[0].Name != "whole" || found[0].Description != "two lines" || found[0].Files != 8 ||
		found[1].Name != "stage" || found[1].Problem == "" || found[2].Folder != "f/skills/x" || found[2].Files != 2 {
		t.Fatalf("found %+v", found)
	}
	if found := a.skills("f"); len(found) != 1 || found[0].Name != "x" {
		t.Fatalf("below f: %+v", found)
	}
}

// TestOnlyGitHub: a redirect to anywhere else is not followed, and the hourly
// limit says when to try again.
func TestOnlyGitHub(t *testing.T) {
	for _, to := range []string{"http://codeload.github.com/x", "https://evil.example/x", "https://codeload.github.com.evil.example/x", "https://user:pass@github.com/x", "https://github.com:8443/x", "https://127.0.0.1/x"} {
		asked := fake{download + one: answer(302, nil, "Location", to), to: answer(200, repo(t, one))}
		var refused *db.ConflictError
		if _, err := newGitHub(asked).archive(t.Context(), "acme/skills", one); !errors.As(err, &refused) || refused.Code != CodeGitHub {
			t.Errorf("%s: %v", to, err)
		}
	}
	moved := fake{download + one: answer(301, nil, "Location", "https://github.com/acme/new.tar.gz"), "https://github.com/acme/new.tar.gz": answer(200, repo(t, one))}
	a, err := newGitHub(moved).archive(t.Context(), "acme/skills", one)
	if err != nil {
		t.Fatal(err)
	}
	a.Close()

	g := newGitHub(fake{"https://api.github.com/repos/acme/skills": answer(403, nil, "X-RateLimit-Remaining", "0", "X-RateLimit-Reset", "1700001500")})
	g.now = func() time.Time { return time.Unix(1700000000, 0) }
	_, _, err = g.repository(t.Context(), "acme/skills")
	var limited *db.RateLimitedError
	if !errors.As(err, &limited) || limited.RetryAfter != 25*time.Minute || !strings.Contains(limited.Msg, "25 minutes") {
		t.Fatalf("limit: %v", err)
	}
}

// TestResolve: owner/name and links name one repository, ref and folder, also
// for a branch with slashes, and nothing else gets asked.
func TestResolve(t *testing.T) {
	api := "https://api.github.com/repos/acme/skills"
	asked := func() fake {
		return fake{api: answer(200, []byte(`{"full_name":"acme/skills","default_branch":"main"}`)),
			api + "/commits/main": answer(200, []byte(one)), api + "/commits/feature/x": answer(200, []byte(two)), api + "/commits/feature": answer(422, nil)}
	}
	for in, want := range map[[3]string][3]string{
		{"acme/skills"}:                                            {"main", "", one},
		{"https://github.com/acme/skills.git"}:                     {"main", "", one},
		{"github.com/acme/skills/tree/main/a/b"}:                   {"main", "a/b", one},
		{"https://github.com/acme/skills/blob/main/a/SKILL.md"}:    {"main", "a", one},
		{"https://github.com/acme/skills/tree/feature/x/skills/a"}: {"feature/x", "skills/a", two},
		{"acme/skills", "feature/x", "/skills/"}:                   {"feature/x", "skills", two},
	} {
		src, err := parseSource(in[0], in[1], in[2])
		if err != nil {
			t.Errorf("%v: %v", in, err)
			continue
		}
		repo, ref, folder, commit, err := newGitHub(asked()).resolve(context.Background(), src)
		if err != nil || repo != "acme/skills" || [3]string{ref, folder, commit} != want {
			t.Errorf("%v: %s %s %s %s %v", in, repo, ref, folder, commit, err)
		}
	}
	for _, in := range [][3]string{{""}, {"acme"}, {"https://gitlab.com/acme/skills"}, {"https://github.com.evil.example/acme/skills"}, {"acme/.."}, {"../skills"}, {"acme/skills?x"},
		{"acme/skills", "../x"}, {"acme/skills", "a..b"}, {"acme/skills", "", "../x"}, {"git@github.com:acme/skills"}} {
		if src, err := parseSource(in[0], in[1], in[2]); err == nil {
			t.Errorf("%v: %+v", in, src)
		}
	}
}

// TestChanges: the difference a person approves names every file that differs.
func TestChanges(t *testing.T) {
	long := ""
	for i := range 30 {
		long += fmt.Sprintf("line %d\n", i)
	}
	f := func(path, data string, exec bool) skillpack.File {
		return skillpack.File{Path: path, Data: []byte(data), Exec: exec}
	}
	got := changes(
		[]skillpack.File{f("SKILL.md", long, false), f("gone", "x\n", false), f("run", "same", false), f("same", "same", false), f("logo", "\x00a", false)},
		[]skillpack.File{f("SKILL.md", strings.Replace(strings.Replace(long, "line 5\n", "line five\n", 1), "line 29\n", "line 29", 1), false), f("logo", "\x00ab", false), f("new", "a\nb\n", true), f("run", "same", true), f("same", "same", false)})
	var lines []string
	for _, c := range got {
		lines = append(lines, fmt.Sprintf("%s %s %t +%d -%d", c.Path, c.Change, c.Binary, c.Added, c.Removed))
	}
	want := "SKILL.md changed false +2 -2|gone removed false +0 -1|logo changed true +0 -0|new added false +2 -0|run changed false +0 -0"
	if strings.Join(lines, "|") != want {
		t.Fatalf("changes:\n%s\nwant\n%s", strings.Join(lines, "|"), want)
	}
	text := "@@ -3,7 +3,7 @@\n line 2\n line 3\n line 4\n-line 5\n+line five\n line 6\n line 7\n line 8\n" +
		"@@ -27,4 +27,4 @@\n line 26\n line 27\n line 28\n-line 29\n+line 29\n\\ No newline at end of file\n"
	if got[0].Diff != text {
		t.Fatalf("diff:\n%s\nwant\n%s", got[0].Diff, text)
	}
	if got[3].Diff != "@@ -0,0 +1,2 @@\n+a\n+b\n" || !got[4].After.Executable || got[4].Before.Executable {
		t.Fatalf("new %+v, run %+v", got[3], got[4])
	}
}
