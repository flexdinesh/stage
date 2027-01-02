package contract

import (
	"cmp"
	"fmt"
	"strings"
)

// Capacity is GET /api/capacity: what each machine can take now (ADR 0040).
type Capacity struct {
	// Project narrows machines to where it can run (nil: every machine).
	Project *CapacityProject `json:"project,omitempty"`
	// Waiting counts the Auto tasks waiting for a machine that is not busy
	// (nil on a shared server).
	Waiting  *int              `json:"waiting,omitempty"`
	Machines []MachineCapacity `json:"machines"`
}

// CapacityProject names a project.
type CapacityProject struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// MachineCapacity is one machine's capacity now.
type MachineCapacity struct {
	ID     int64   `json:"id"`
	Label  string  `json:"label"`
	OS     *string `json:"os"`               // macos, linux or other
	Distro *string `json:"distro,omitempty"` // a Linux machine's os-release ID
	// Here: the machine this request came from.
	Here   bool `json:"here"`
	Online bool `json:"online"`
	// Usable: work can start there now: it is online with a harness set up,
	// and, for a project, has a workspace of it. Unusable says why not.
	Usable   bool   `json:"usable"`
	Unusable string `json:"unusable,omitempty"`
	// Busy: at its run limit, or loaded. BusyReason says which.
	Busy       bool   `json:"busy"`
	BusyReason string `json:"busyReason,omitempty"`
	// Load is ok, busy, overloaded or unknown (ADR 0038).
	Load string `json:"load"`
	// Runs are the runs Stage has there now and RunLimit how many hold back
	// Auto starts (null: no limit). Both are omitted on someone else's machine.
	Runs     *int `json:"runs,omitempty"`
	RunLimit *int `json:"runLimit,omitempty"`
	// Harnesses are its harness connections that are set up.
	Harnesses []HarnessCapacity `json:"harnesses"`
	// Projects are the projects with a workspace there (without Project).
	Projects []CapacityProject `json:"projects,omitempty"`
}

// HarnessCapacity is a harness connection work can start on.
type HarnessCapacity struct {
	ConnectionID int64  `json:"connectionId"`
	Harness      string `json:"harness"`
	Name         string `json:"name"`
	// Workspaces are the project's workspaces there (with Project):
	// connectionId and a workspaceId are a create_task destination.
	Workspaces []CapacityWorkspace `json:"workspaces,omitempty"`
}

// CapacityWorkspace is a workspace work can start in.
type CapacityWorkspace struct {
	WorkspaceID string `json:"workspaceId"`
	Path        string `json:"path"`
}

// Discovery is the one line that tells an agent more than one machine can run
// c's project ("": at most one can). cli is its CLI's name.
func (c Capacity) Discovery(cli string) string {
	var labels []string
	for _, m := range c.Machines {
		if m.Usable {
			label := m.Label
			if m.Here {
				label += " (this one)"
			}
			labels = append(labels, label)
		}
	}
	if len(labels) < 2 || c.Project == nil {
		return ""
	}
	return fmt.Sprintf("%d machines can run %s: %s. Before you plan or start Stage tasks, see what each can take: %s capacity --project %d (machine_capacity).",
		len(labels), c.Project.Title, strings.Join(labels, ", "), cmp.Or(cli, "stage"), c.Project.ID)
}
