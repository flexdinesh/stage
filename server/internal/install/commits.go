package install

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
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
	if err := g.apiJSON(ctx, "/repos/"+g.Repo+"/commits/"+url.PathEscape(branch), &c); err != nil {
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
