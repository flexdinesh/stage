package install

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

func commitsServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/repos/o/r/commits/main", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"sha":"` + testSHA + `"}`))
	})
	mux.HandleFunc("GET /api/repos/o/r/compare/{spec}", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("spec") {
		case "v0.1.0..." + testSHA:
			// Large objects before the status, and files after it beyond any cap.
			w.Write([]byte(`{"base_commit":{"sha":"x","files":[1,2,3]},"status":"ahead","files":[` + strings.Repeat(`{"patch":"xxxxxxxxxxxxxxxx"},`, 1<<17) + `{}]}`))
		case "bad...main":
			w.Write([]byte(`{"status":"weird"}`))
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /api/repos/o/r/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"tag_name":"v0.1.0"},{"tag_name":"v0.10.0"},{"tag_name":"v0.2.0-rc.1","prerelease":true},{"tag_name":"v0.3.0","draft":true},{"tag_name":"nightly"},{"tag_name":"v0.9.1"}]`))
	})
	mux.HandleFunc("GET /o/r/raw/{ref}/scripts/install-dev.sh", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("script at " + r.PathValue("ref")))
	})
	mux.HandleFunc("GET /api/repos/o/r/contents/scripts/install-dev.sh", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("Accept") != "application/vnd.github.raw" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		w.Write([]byte("api script at " + r.URL.Query().Get("ref")))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestGitHubCommits(t *testing.T) {
	srv := commitsServer(t)
	ctx := context.Background()
	g := &GitHub{Repo: "o/r", Web: srv.URL, API: srv.URL + "/api", Client: srv.Client()}
	if sha, err := g.Head(ctx, "main"); err != nil || sha != testSHA {
		t.Fatalf("head: %q %v", sha, err)
	}
	if st, err := g.Compare(ctx, "v0.1.0", testSHA); err != nil || st != CompareAhead {
		t.Fatalf("compare: %q %v", st, err)
	}
	if _, err := g.Compare(ctx, "bad", "main"); err == nil {
		t.Fatal("unknown status accepted")
	}
	if _, err := g.Compare(ctx, "missing", "main"); err == nil {
		t.Fatal("404 accepted")
	}
	vs, err := g.StableReleases(ctx)
	if err != nil || !slices.Equal(vs, []string{"0.10.0", "0.9.1", "0.1.0"}) {
		t.Fatalf("releases: %v %v", vs, err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "a.sh")
	if err := g.FetchFile(ctx, testSHA, "scripts/install-dev.sh", dest, 1<<10); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "script at "+testSHA {
		t.Fatalf("anonymous fetch: %q", b)
	}
	g.Token = "tok"
	dest = filepath.Join(dir, "b.sh")
	if err := g.FetchFile(ctx, testSHA, "scripts/install-dev.sh", dest, 1<<10); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "api script at "+testSHA {
		t.Fatalf("token fetch: %q", b)
	}
	if err := g.FetchFile(ctx, testSHA, "scripts/missing.sh", filepath.Join(dir, "c.sh"), 1<<10); err == nil {
		t.Fatal("missing file fetched")
	}
}
