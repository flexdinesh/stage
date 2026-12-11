package api

import (
	"strings"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// workerInstall is the command that installs a worker on a new machine
// pinned to main's build: headless, without its own server service (a
// machine runs the server or a worker per identity; `stage worker join`
// refuses while the server service is installed). Stable: install.sh at the
// release; dev: install-dev.sh at the commit. "" when main's build cannot be
// pinned (an unstamped version or a modified tree).
func workerInstall(main updates.Build) string {
	const base = "curl -fsSL https://raw.githubusercontent.com/" + install.Repo + "/main/scripts/"
	const flags = " | sh -s -- --headless --no-service "
	switch channel := workerchan.ChannelOf(main.Version); {
	case channel == workerchan.ChannelStable:
		return base + "install.sh" + flags + "--version " + main.Version
	case workerchan.ValidTarget(workerchan.ChannelDev, main.Commit):
		return base + "install-dev.sh" + flags + main.Commit
	}
	return ""
}

// inferredCLI is the default CLI name of a build's identity, from its
// version: stage-dev for a dev build, else stage; fallback when the version
// is unknown. It names a worker's CLI before the worker has reported one.
func inferredCLI(version, fallback string) string {
	switch {
	case strings.TrimSpace(version) == "":
		return fallback
	case workerchan.ChannelOf(version) == workerchan.ChannelDev:
		return "stage-dev"
	}
	return "stage"
}
