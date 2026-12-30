package worker

import "testing"

func TestUnencrypted(t *testing.T) {
	for url, want := range map[string]bool{
		"https://stage.example.com":        false,
		"http://localhost:7380":            false,
		"http://127.0.0.2:7380":            false,
		"http://[::1]:7380":                false,
		"http://100.64.0.1:7380":           false,
		"http://100.127.255.254":           false,
		"http://[fd7a:115c:a1e0::1]:7380":  false,
		"http://Studio.tail1234.ts.net":    false,
		"http://stage.example.com":         true,
		"http://studio:7380":               true,
		"http://192.168.1.20:7380":         true,
		"http://100.128.0.1":               true,
		"http://[fd7a:115c:a1e1::1]":       true,
		"http://evilts.net":                true,
		"http://m.ts.net.example.com:7380": true,
	} {
		if got := Unencrypted(url); got != want {
			t.Errorf("Unencrypted(%q) = %v, want %v", url, got, want)
		}
	}
}
