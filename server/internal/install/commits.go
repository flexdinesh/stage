package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Commits reads the repository's commits for Stage Dev updates, which
// build from a commit of main (docs/development.md).
type Commits interface {
	// Head is branch's newest commit (40 hex).
	Head(ctx context.Context, branch string) (string, error)
	// FetchFile downloads path at ref into dest (at most max bytes).
	FetchFile(ctx context.Context, ref, path, dest string, max int64) error
}

var headRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (g *GitHub) Head(ctx context.Context, branch string) (string, error) {
	var c struct {
		SHA string `json:"sha"`
	}
	if err := g.apiGet(ctx, "/repos/"+g.Repo+"/commits/"+url.PathEscape(branch), &c, g.unknownRef(branch)); err != nil {
		return "", err
	}
	if !headRe.MatchString(c.SHA) {
		return "", newErr(CodeNetwork, "retry later", "GitHub returned an invalid commit for %s", branch)
	}
	return c.SHA, nil
}

func (g *GitHub) FetchFile(ctx context.Context, ref, path, dest string, max int64) error {
	var u, accept string
	if g.Token != "" {
		u = g.API + "/repos/" + g.Repo + "/contents/" + escapePath(path) + "?ref=" + url.QueryEscape(ref)
		accept = "application/vnd.github.raw"
	} else {
		u = g.Web + "/" + g.Repo + "/raw/" + url.PathEscape(ref) + "/" + escapePath(path)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	g.auth(req)
	resp, err := g.client().Do(req)
	if err != nil {
		return netErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusNotFound {
			return newErr(CodeNetwork, tokenFix(g.Token), "github.com/%s has no %s at %s", g.Repo, path, ref)
		}
		return httpErr(resp, g.Repo)
	}
	return saveBody(resp.Body, dest, max)
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// Comparison statuses (GitHub's compare API, head relative to base).
const (
	CompareAhead     = "ahead"
	CompareBehind    = "behind"
	CompareIdentical = "identical"
	CompareDiverged  = "diverged"
)

// Compare is head's status relative to base (commits, tags or branches):
// ahead (base is an ancestor of head), behind, identical or diverged.
func (g *GitHub) Compare(ctx context.Context, base, head string) (string, error) {
	var status string
	path := "/repos/" + g.Repo + "/compare/" + url.PathEscape(base) + "..." + url.PathEscape(head) + "?per_page=1"
	if err := g.apiRead(ctx, path, g.unknownRef(base+" or "+head), func(r io.Reader) error {
		var err error
		status, err = topLevelString(io.LimitReader(r, metaMax), "status")
		return err
	}); err != nil {
		return "", err
	}
	switch status {
	case CompareAhead, CompareBehind, CompareIdentical, CompareDiverged:
		return status, nil
	}
	return "", newErr(CodeNetwork, "retry later", "GitHub returned an unknown comparison status %q", status)
}

// StableReleases lists the published stable versions (X.Y.Z, no drafts or
// pre-releases), newest first, from the latest 100 releases.
func (g *GitHub) StableReleases(ctx context.Context) ([]string, error) {
	var rels []struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := g.apiJSON(ctx, "/repos/"+g.Repo+"/releases?per_page=100", &rels); err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range rels {
		v := strings.TrimPrefix(r.TagName, "v")
		if r.Draft || r.Prerelease || !strings.HasPrefix(r.TagName, "v") || !ValidVersion(v) || Prerelease(v) {
			continue
		}
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b string) int { return CompareVersions(b, a) })
	return out, nil
}

// unknownRef is the 404 error for refs GitHub does not know.
func (g *GitHub) unknownRef(refs string) func() error {
	return func() error {
		return newErr(CodeNetwork, tokenFix(g.Token), "github.com/%s does not know %s", g.Repo, refs)
	}
}

// topLevelString reads key's string value from the JSON object in r,
// stopping there: a comparison lists its commits and files after its
// status, which can be far larger than the status needs.
func topLevelString(r io.Reader, key string) (string, error) {
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return "", errors.New("not a JSON object")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return "", err
		}
		k, ok := t.(string)
		if !ok {
			return "", errors.New("bad JSON key")
		}
		if k == key {
			var v string
			err := dec.Decode(&v)
			return v, err
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no %s in the response", key)
}
