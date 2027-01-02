package worker

import (
	"net/url"
	"strings"
	"testing"
)

// namedHost is the host a link names, read without net/url: what stands
// between the scheme and the path.
func namedHost(link string) string {
	_, rest, _ := strings.Cut(strings.TrimSpace(link), "://")
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// An accepted link gives a base URL that requests can extend, on exactly the
// host the link names, and the link built from the base and the code reads
// back the same.
func FuzzParseLink(f *testing.F) {
	for _, s := range []string{
		"https://stage.example.com/join#stage_pc_1_abc",
		"  http://devbox:7380/stage/join/#c\n",
		"http://[fe80::1%25en0]:7380/join#c",
		"https://stage.example.com/a%3Fb/join?from=mail#c",
		"https://stage.example.com@other.example/join#c",
		"https:stage.example.com/join#c",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, link string) {
		base, code, err := ParseLink(link)
		if err != nil {
			return
		}
		const route = "/api/worker/join"
		u, err := url.Parse(base + route)
		if err != nil {
			t.Fatalf("%q gives the base %q: %v", link, base, err)
		}
		if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || !strings.HasSuffix(u.Path, route) {
			t.Fatalf("%q gives the base %q, which requests cannot extend", link, base)
		}
		if host, _ := url.PathUnescape(namedHost(link)); u.Host != host {
			t.Fatalf("%q points at %q, want %q", link, u.Host, host)
		}
		rebuilt := base + "/join" + (&url.URL{Fragment: code}).String()
		if base2, code2, err := ParseLink(rebuilt); err != nil || base2 != base || code2 != code {
			t.Fatalf("%q gives %q and %q, but %q gives %q and %q (%v)", link, base, code, rebuilt, base2, code2, err)
		}
	})
}
