package api

import (
	"testing"

	"github.com/flexdinesh/stage/server/internal/updates"
)

func TestWorkerInstallPinsMainBuild(t *testing.T) {
	const sha = "c0410f5f07a560f78848baa3660f56c1ccfb93b1"
	const base = "curl -fsSL https://raw.githubusercontent.com/flexdinesh/stage/main/scripts/"
	for name, tc := range map[string]struct {
		main updates.Build
		want string
	}{
		"stable release":    {updates.Build{Version: "0.1.15", Commit: sha}, base + "install.sh | sh -s -- --headless --no-service --version 0.1.15"},
		"dev at a commit":   {updates.Build{Version: "0.0.0-dev.gc0410f5f07a5", Commit: sha}, base + "install-dev.sh | sh -s -- --headless --no-service " + sha},
		"dev, dirty tree":   {updates.Build{Version: "0.0.0-dev.gc0410f5f07a5", Commit: sha + "-dirty"}, ""},
		"unstamped, no sha": {updates.Build{Version: "dev", Commit: ""}, ""},
	} {
		if got := workerInstall(tc.main); got != tc.want {
			t.Errorf("%s: workerInstall = %q, want %q", name, got, tc.want)
		}
	}
}

func TestInferredCLI(t *testing.T) {
	for _, tc := range []struct{ version, fallback, want string }{
		{"0.1.15", "stage-dev", "stage"},
		{"0.0.0-dev.gc0410f5f07a5", "stage", "stage-dev"},
		{"", "stage-dev", "stage-dev"},
		{"  ", "stage", "stage"},
	} {
		if got := inferredCLI(tc.version, tc.fallback); got != tc.want {
			t.Errorf("inferredCLI(%q, %q) = %q, want %q", tc.version, tc.fallback, got, tc.want)
		}
	}
}
