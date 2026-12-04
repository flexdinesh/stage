package cli_test

import "net/http"

// newerServerCheck answers the read-only requests a usage error for an
// unknown command, flag or tool makes (the server's MCP tool list and
// health, ADR 0028) as a server without them, so tests that count API
// requests see only operations. It reports whether it answered r.
func newerServerCheck(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/mcp" && r.URL.Path != "/api/health" {
		return false
	}
	http.NotFound(w, r)
	return true
}
