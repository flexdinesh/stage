package opencode_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/opencode"
)

// An accepted link gives an endpoint on exactly the host the link names,
// that later requests can use, and the link built from the endpoint and the
// code reads back the same. An error never shows the code.
func FuzzParsePairLink(f *testing.F) {
	const code = "abc_-1-pair-code"
	for _, s := range []string{
		"  https://devbox.example:49374/auth/connect/CODE \n",
		"http://devbox/auth/connect/CODE%3Fx%23y",
		"http://devbox@other.example/auth/connect/CODE",
		"http://devbox/auth/connect/CODE?x=1",
		"http://devbox/auth/connect/CODE%zz",
		"devbox:49374/auth/connect/CODE",
	} {
		f.Add(strings.ReplaceAll(s, "CODE", code))
	}
	f.Fuzz(func(t *testing.T, link string) {
		endpoint, got, err := opencode.ParsePairLink(link)
		if err != nil {
			if strings.Contains(err.Error(), code) {
				t.Fatalf("%q: the error shows the code: %v", link, err)
			}
			return
		}
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			t.Fatalf("%q gives the endpoint %q (%v)", link, endpoint, err)
		}
		_, rest, _ := strings.Cut(strings.TrimSpace(link), "://")
		named, _, _ := strings.Cut(rest, "/")
		if host, _ := url.PathUnescape(named); u.Host != host {
			t.Fatalf("%q points at %q, want %q", link, u.Host, host)
		}
		rebuilt := endpoint + "/auth/connect/" + url.PathEscape(got)
		if endpoint2, code2, err := opencode.ParsePairLink(rebuilt); err != nil || endpoint2 != endpoint || code2 != got {
			t.Fatalf("%q gives %q and %q, but %q gives %q and %q (%v)", link, endpoint, got, rebuilt, endpoint2, code2, err)
		}
	})
}
