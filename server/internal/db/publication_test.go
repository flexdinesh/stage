package db

import "testing"

// Sanitizing rules v1 (#901): only absolute http(s) URLs on public hosts,
// with no credentials and outside every session URL, are shareable.
func TestShareableURL(t *testing.T) {
	private := []string{"https://harness.example/session/abc", "http://127.0.0.1:3773/env/s1"}
	for raw, want := range map[string]bool{
		"https://github.com/o/r/pull/9":             true,
		"http://ci.example/run/1?page=2":            true,
		"https://harness.example/other":             true,
		"https://harness.example/session/abc":       false,
		"https://harness.example/session/abc/turn":  false,
		"https://harness.example/session/abcdef":    true,
		"http://127.0.0.1:3773/env/s1":              false,
		"http://localhost:5173/":                    false,
		"https://box.local/x":                       false,
		"https://intranet/x":                        false,
		"https://10.0.0.5/x":                        false,
		"https://192.168.1.2/x":                     false,
		"https://[::1]/x":                           false,
		"https://8.8.8.8/x":                         true,
		"https://alice:pw@git.example/r":            false,
		"https://files.example/a?token=s":           false,
		"https://files.example/a?X-Amz-Signature=s": false,
		"https://app.example/cb#access_token=s":     false,
		"file:///home/alice/x":                      false,
		"ssh://box.example/deploy":                  false,
		"vscode://file/home/alice":                  false,
		"/home/alice/worktree":                      false,
		"github.com/o/r":                            false,
		"mailto:a@example.com":                      false,
		"":                                          false,
	} {
		if _, got := shareableURL(raw, private); got != want {
			t.Errorf("shareableURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSanitizeShareable(t *testing.T) {
	got, ok := sanitizeShareable(Shareable{Summary: "  ", Commit: "xyz", PRURL: "http://localhost/pr",
		Links: []ReportLink{{Label: "", URL: "https://ci.example/1"}, {Label: "/home/alice", URL: "https://ci.example/2"}, {Label: "C:\\Users\\a", URL: "https://ci.example/3"}}}, nil)
	if ok {
		t.Fatalf("nothing shareable kept: %+v", got)
	}
	got, ok = sanitizeShareable(Shareable{Summary: " Done ", Commit: " ABCDEF1 ",
		Links: []ReportLink{{Label: " CI ", URL: " https://ci.example/1 "}, {Label: "CI", URL: "https://ci.example/1"}}}, nil)
	if !ok || *got.Summary != "Done" || *got.Commit != "abcdef1" || got.PRURL != nil || len(got.Links) != 1 || got.Links[0] != (ReportLink{Label: "CI", URL: "https://ci.example/1"}) {
		t.Fatalf("sanitized %+v", got)
	}
}
