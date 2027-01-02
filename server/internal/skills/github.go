package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
)

// CodeGitHub: GitHub did not answer, or not with what was asked.
const CodeGitHub = "github_unavailable"

// hosts are the only ones asked, also after a redirect.
var hosts = []string{"api.github.com", "github.com", "codeload.github.com"}

const (
	// maxDownload is the largest archive taken, and maxUnpacked and
	// maxEntries the most it may hold.
	maxDownload = 64 << 20
	maxUnpacked = 512 << 20
	maxEntries  = 50_000
	// downloadTime bounds one archive, answerTime everything else.
	downloadTime = 2 * time.Minute
	answerTime   = 15 * time.Second
	// maxRefParts is how many parts of a link's path can be the branch name.
	maxRefParts = 4
)

// gitHub reads public repositories. It sends no credentials.
type gitHub struct {
	http *http.Client
	now  func() time.Time
	// slots bounds the archives on disk at once.
	slots chan struct{}
}

// newGitHub sends its requests through next (nil: the network).
func newGitHub(next http.RoundTripper) *gitHub {
	if next == nil {
		next = http.DefaultTransport
	}
	return &gitHub{http: &http.Client{Transport: onlyGitHub{next}}, now: time.Now, slots: make(chan struct{}, 2)}
}

// onlyGitHub refuses every request, redirects included, that leaves GitHub or
// carries a credential.
type onlyGitHub struct{ next http.RoundTripper }

func (o onlyGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || !slices.Contains(hosts, r.URL.Host) || r.URL.User != nil || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		return nil, fmt.Errorf("refused to ask %s", r.URL.Host)
	}
	return o.next.RoundTrip(r)
}

func unavailable(format string, args ...any) error {
	return &db.ConflictError{Code: CodeGitHub, Msg: fmt.Sprintf(format, args...)}
}

// errNone: GitHub has no such repository, ref or commit.
var errNone = errors.New("not found on GitHub")

// get reads url, at most max bytes of it, into w.
func (g *gitHub) get(ctx context.Context, url, accept string, max int64, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "stage")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	res, err := g.http.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return unavailable("GitHub took too long to answer. Try again.")
		}
		return unavailable("Stage couldn't reach GitHub: %v", errors.Unwrap(err))
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w (%d)", errNone, res.StatusCode)
	case http.StatusForbidden, http.StatusTooManyRequests:
		if wait, ok := g.limited(res.Header); ok {
			return &db.RateLimitedError{RetryAfter: wait, Msg: fmt.Sprintf("GitHub's hourly limit for this server is used up. Try again in %s, at %s UTC.", minutes(wait), g.now().Add(wait).UTC().Format("15:04"))}
		}
		return unavailable("GitHub refused the request (%s). Try again in a few minutes.", res.Status)
	default:
		return unavailable("GitHub answered %s. Try again later.", res.Status)
	}
	n, err := io.Copy(w, io.LimitReader(res.Body, max+1))
	switch {
	case err != nil && ctx.Err() == context.DeadlineExceeded:
		return unavailable("The download took too long. Try again.")
	case err != nil:
		return unavailable("The download from GitHub stopped: %v", err)
	case n > max:
		return db.Invalid("The repository is too large: Stage downloads at most %d MB.", max>>20)
	}
	return nil
}

// limited is how long GitHub asks to wait.
func (g *gitHub) limited(h http.Header) (time.Duration, bool) {
	if after, err := strconv.Atoi(h.Get("Retry-After")); err == nil && after >= 0 {
		return max(time.Duration(after)*time.Second, time.Second), true
	}
	if reset, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && h.Get("X-RateLimit-Remaining") == "0" {
		return max(time.Unix(reset, 0).Sub(g.now()), time.Second), true
	}
	return 0, false
}

func minutes(d time.Duration) string {
	if n := int((d + time.Minute - 1) / time.Minute); n != 1 {
		return fmt.Sprintf("%d minutes", n)
	}
	return "a minute"
}

// commit is the commit ref names now (errNone: nothing).
func (g *gitHub) commit(ctx context.Context, repo, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	var b strings.Builder
	if err := g.get(ctx, "https://api.github.com/repos/"+repo+"/commits/"+escape(ref), "application/vnd.github.sha", 1<<20, &b); err != nil {
		return "", err
	}
	if !commitSHA.MatchString(b.String()) {
		return "", unavailable("GitHub did not name a commit for %s.", ref)
	}
	return b.String(), nil
}

// repository is repo's name as GitHub has it, and its default branch.
func (g *gitHub) repository(ctx context.Context, repo string) (name, branch string, err error) {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	var b strings.Builder
	err = g.get(ctx, "https://api.github.com/repos/"+repo, "application/vnd.github+json", 4<<20, &b)
	if errors.Is(err, errNone) {
		return "", "", db.Invalid("There is no public repository %s on GitHub.", repo)
	}
	if err != nil {
		return "", "", err
	}
	var out struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
	}
	if json.Unmarshal([]byte(b.String()), &out) != nil || checkRepo(out.FullName) != nil || checkRef(out.DefaultBranch) != nil || out.Private {
		return "", "", unavailable("GitHub did not describe %s as a public repository.", repo)
	}
	return out.FullName, out.DefaultBranch, nil
}

// resolve finds the repository, ref, folder and commit s names.
func (g *gitHub) resolve(ctx context.Context, s source) (repo, ref, folder, commit string, err error) {
	repo, branch, err := g.repository(ctx, s.repo)
	if err != nil {
		return "", "", "", "", err
	}
	if s.tree == "" {
		ref = s.ref
		if ref == "" {
			ref = branch
		}
		commit, err = g.commit(ctx, repo, ref)
		if errors.Is(err, errNone) {
			err = db.Invalid("%s has no branch, tag or commit %s.", repo, ref)
		}
		return repo, ref, s.folder, commit, err
	}
	// The branch of a link can have slashes too: the shortest that exists.
	parts := strings.Split(s.tree, "/")
	for n := 1; n <= min(len(parts), maxRefParts); n++ {
		ref, folder = strings.Join(parts[:n], "/"), strings.Join(parts[n:], "/")
		if commit, err = g.commit(ctx, repo, ref); !errors.Is(err, errNone) {
			return repo, ref, folder, commit, err
		}
	}
	return "", "", "", "", db.Invalid("%s has no branch, tag or commit at the start of %s.", repo, s.tree)
}

// archive downloads repo at commit and lists what is in it. The caller closes
// it.
func (g *gitHub) archive(ctx context.Context, repo, commit string) (*archive, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTime)
	defer cancel()
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, unavailable("Stage is busy with other downloads. Try again.")
	}
	f, err := os.CreateTemp("", "stage-skills-*.tar.gz")
	if err != nil {
		<-g.slots
		return nil, err
	}
	a := &archive{commit: commit, file: f, release: func() { <-g.slots }}
	err = g.get(ctx, "https://codeload.github.com/"+repo+"/tar.gz/"+commit, "", maxDownload, f)
	if errors.Is(err, errNone) {
		err = db.Invalid("GitHub no longer has %s.", at(repo, commit))
	}
	if err == nil {
		err = a.scan(ctx)
	}
	if err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}
