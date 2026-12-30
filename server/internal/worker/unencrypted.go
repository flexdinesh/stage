package worker

import (
	"net/netip"
	"net/url"
	"strings"
)

// tailnets are Tailscale's address ranges: WireGuard encrypts that path.
var tailnets = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fd7a:115c:a1e0::/48"),
}

// Unencrypted reports whether a server URL sends the machine token in the
// clear: http to a host that is neither loopback nor Tailscale (ADR 0002
// "Security model"). It only reads the URL and resolves no name.
func Unencrypted(serverURL string) bool {
	u, err := url.Parse(serverURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host != "localhost" && !strings.HasSuffix(host, ".ts.net")
	}
	ip = ip.Unmap()
	for _, p := range tailnets {
		if p.Contains(ip) {
			return false
		}
	}
	return !ip.IsLoopback()
}
