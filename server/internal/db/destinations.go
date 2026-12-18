package db

import (
	"path"
	"strings"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// WorkspaceTitle is the display title safe for a scoped destination summary.
func WorkspaceTitle(title, root string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = root
	}
	title = strings.ReplaceAll(title, "\\", "/")
	if title == root || path.IsAbs(title) || (len(title) >= 3 && title[1:3] == ":/") || strings.Contains(title, "://") {
		title = path.Base(title)
	}
	if title == "." || title == "/" || title == "" {
		return "Workspace"
	}
	return title
}

type (
	Destination       = contract.Destination
	ProjectSummary    = contract.ProjectSummary
	ConnectionSummary = contract.ConnectionSummary
)

func SummarizeConnection(c HarnessConnection, name string) ConnectionSummary {
	return contract.SummarizeConnection(c, name)
}
