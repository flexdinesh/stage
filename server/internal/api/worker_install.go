package api

import (
	"strings"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/updates"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// workerInstall pins Stage Worker to the server's release or source commit.
// An unstamped build or modified tree has no reproducible install command.
func workerInstall(main updates.Build) string {
	const base = "curl -fsSL https://raw.githubusercontent.com/" + install.Repo + "/main/scripts/"
	switch channel := workerchan.ChannelOf(main.Version); {
	case channel == workerchan.ChannelStable:
		return base + "install-worker.sh | sh -s -- --version " + main.Version
	case workerchan.ValidTarget(workerchan.ChannelDev, main.Commit):
		return base + "install-dev.sh | sh -s -- --worker " + main.Commit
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
