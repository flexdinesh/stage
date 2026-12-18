package contract

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

const PublicOriginMessage = "Set STAGE_PUBLIC_URL to the browser origin. Use HTTPS, or HTTP on loopback for local testing."

var errPublicOrigin = errors.New(PublicOriginMessage)

// ParsePublicOrigin validates the operator-controlled browser origin. HTTPS
// may terminate at the proxy. Loopback HTTP is for local testing.
func ParsePublicOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") {
		return "", errPublicOrigin
	}
	host := strings.ToLower(u.Hostname())
	ip, ipErr := netip.ParseAddr(host)
	if ipErr == nil && ip.Zone() != "" {
		return "", errPublicOrigin
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !(host == "localhost" || ip.IsLoopback())) {
		return "", errPublicOrigin
	}
	if ipErr != nil && (strings.HasPrefix(u.Host, "[") || !dnsName(host)) {
		return "", errPublicOrigin
	}
	if ipErr == nil {
		host = ip.String()
		if ip.Is6() {
			host = "[" + host + "]"
		}
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", errPublicOrigin
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.Itoa(n)
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return "", errPublicOrigin
	}
	return u.Scheme + "://" + host, nil
}

func dnsName(host string) bool {
	if len(host) > 253 {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	// Browsers interpret a numeric final label as an IPv4 address, even
	// when netip rejects its noncanonical spelling.
	last := host[strings.LastIndexByte(host, '.')+1:]
	if digits, hex := strings.CutPrefix(last, "0x"); hex {
		return strings.Trim(digits, "0123456789abcdef") != ""
	}
	return strings.Trim(last, "0123456789") != ""
}
