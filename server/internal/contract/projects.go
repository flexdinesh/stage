package contract

import (
	"cmp"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/execution"
)

// HarnessConnection is one harness instance. At most one per harness is
// active; a replaced instance is retired and keeps its tasks and bindings.
type HarnessConnection struct {
	Configured   bool   `json:"configured"`
	ID           int64  `json:"id"`
	MachineID    int64  `json:"machineId"`
	Harness      string `json:"harness"`
	AutoComplete bool   `json:"autoComplete"`
	Active       bool   `json:"active"`
	// Label is the display name of the instance.
	Label       string  `json:"label"`
	RetiredAt   *string `json:"retiredAt"`
	ForgottenAt *string `json:"forgottenAt"`
	// Tasks and Bindings count what stays on the connection.
	Tasks    int `json:"tasks"`
	Bindings int `json:"bindings"`
	// NewTaskConfig is the model and options pinned for new tasks here
	// (permission and mode empty; nil = the harness default).
	NewTaskConfig *execution.Config `json:"newTaskConfig"`
}

// ProjectBinding binds a Stage project to a harness project and workspace.
type ProjectBinding struct {
	ID                int64   `json:"id"`
	ProjectID         int64   `json:"projectId"`
	ConnectionID      int64   `json:"connectionId"`
	Harness           string  `json:"harness"`
	ExternalProjectID string  `json:"externalProjectId"`
	Workspace         string  `json:"workspace"`
	Revision          int64   `json:"revision"`
	Status            string  `json:"status"`
	ObservedWorkspace *string `json:"observedWorkspace"`
	// ConnectionActive is false for a binding on a replaced instance.
	ConnectionActive bool             `json:"connectionActive"`
	ConnectionLabel  string           `json:"connectionLabel"`
	Primary          bool             `json:"primary"`
	Rule             string           `json:"rule"`
	MachineID        int64            `json:"machineId"`
	Title            string           `json:"title"`
	Remote           string           `json:"remote"`
	Subpath          string           `json:"subpath"`
	FileHost         *int64           `json:"fileHost"`
	EvidenceAt       *time.Time       `json:"evidenceAt"`
	Facts            []execution.Fact `json:"facts"`
	Replaces         int64            `json:"-"`
}

// ProjectIcon is the small descriptor carried by human project group reads.
// Image bytes are fetched separately. Only a discovered icon names a connection.
type ProjectIcon struct {
	ImageKey     string `json:"imageKey,omitempty"`
	Initials     string `json:"initials,omitempty"`
	Color        string `json:"color,omitempty"`
	ConnectionID int64  `json:"connectionId,omitempty"`
}

// Project is a Stage project with its active bindings.
type Project struct {
	Icon       ProjectIcon      `json:"-"`
	ID         int64            `json:"id"`
	Bindings   []ProjectBinding `json:"bindings"`
	Title      string           `json:"title"`
	ArchivedAt *time.Time       `json:"archivedAt"`
	CreatedAt  time.Time        `json:"createdAt"`
	CreatedBy  int64            `json:"createdBy"` // user who created it
	// SourceMachineID: the machine whose agent gateway forwarded the create
	// (nil: not through a gateway).
	SourceMachineID *int64    `json:"sourceMachineId"`
	UpdatedAt       time.Time `json:"updatedAt"`
	// LastActivityAt: latest task or journal activity (nil when none).
	LastActivityAt *time.Time `json:"lastActivityAt"`
	// Origin is "discovered" for a project discovery imported, else nil.
	Origin     *string    `json:"origin"`
	ImportedAt *time.Time `json:"importedAt"`
	// Repos: distinct normalized origin remotes of the active bindings'
	// workspaces. Search metadata only; titles and paths stay authoritative.
	Repos   []string       `json:"repos"`
	Aliases []ProjectAlias `json:"aliases"`
	// TeamID is the project's team (0: unscoped). Internal, never serialized.
	TeamID int64 `json:"-"`
	// CatalogGroup: discovery or a membership edit created the project.
	CatalogGroup bool `json:"-"`
	// Referenced: tasks, schedules or snippets name the project.
	Referenced bool `json:"-"`
}

// ImportSummary counts the projects one connection's discovery created in
// the recent window (ImportNoticeWindow), with the latest import time.
type ImportSummary struct {
	ConnectionID int64     `json:"connectionId"`
	Harness      string    `json:"harness"`
	Count        int       `json:"count"`
	At           time.Time `json:"at"`
}

// Workspace is the persisted inventory and its current resolution.
type Workspace struct {
	ConnectionID    int64               `json:"connectionId"`
	WorkspaceID     string              `json:"workspaceId"`
	ExternalID      string              `json:"externalId"`
	Title           string              `json:"title"`
	Workspace       string              `json:"workspace"`
	Available       bool                `json:"available"`
	Importable      bool                `json:"importable"`
	HarnessArchived bool                `json:"harnessArchived"`
	BlockedReason   string              `json:"blockedReason"` // why the harness will not start a session here; "" when nothing stops it
	ActiveAt        *time.Time          `json:"activeAt"`
	LastTaskAt      *time.Time          `json:"lastTaskAt"` // newest pinned task's creation, scheduled runs excluded (catalog reads only)
	ProjectID       *int64              `json:"projectId"`
	GroupProjectID  *int64              `json:"groupProjectId"`
	BindingID       *int64              `json:"bindingId"`
	Primary         bool                `json:"primary"`
	FileHost        *int64              `json:"fileHost"`
	CanonicalPath   string              `json:"canonicalPath"`
	Remote          string              `json:"remote"`
	Subpath         string              `json:"subpath"`
	IdentityKey     string              `json:"identityKey"`
	EvidenceAt      *time.Time          `json:"evidenceAt"`
	EvidenceSource  string              `json:"evidenceSource"`
	Declined        bool                `json:"declined"`
	Resolution      WorkspaceResolution `json:"resolution"`
}

type WorkspaceResolution struct {
	Outcome    string  `json:"outcome"`
	Reason     string  `json:"reason"`
	Rule       string  `json:"rule"`
	Candidates []int64 `json:"candidates"`
}

type ProjectAlias struct {
	ID       int64     `json:"id"`
	Title    string    `json:"title"`
	MergedAt time.Time `json:"mergedAt"`
}

type ProjectEvent struct {
	// Attribution is the admitted actor and cause; historical when NULL.
	Attribution
	ID        int64     `json:"id"`
	ProjectID int64     `json:"-"`
	Type      string    `json:"type"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"createdAt"`
	CreatedBy int64     `json:"createdBy"`
}

// Destination is the safe display and selection projection of a workspace.
type Destination struct {
	ConnectionID    int64  `json:"connectionId"`
	WorkspaceID     string `json:"workspaceId"`
	Title           string `json:"title"`
	ConnectionLabel string `json:"connectionLabel"`
	MachineLabel    string `json:"machineLabel"`
	Discriminator   string `json:"discriminator,omitempty"`
	GroupProjectID  *int64 `json:"groupProjectId,omitempty"`
	Available       bool   `json:"available"`
	// Reason: why a listed workspace is not available, when Available is false.
	Reason string `json:"reason,omitempty"`
}

// ProjectSummary exposes project identity and aliases without catalog details.
type ProjectSummary struct {
	ID         int64          `json:"id"`
	Title      string         `json:"title"`
	ArchivedAt *time.Time     `json:"archivedAt"`
	Aliases    []ProjectAlias `json:"aliases"`
}

type ConnectionSummary struct {
	ID         int64  `json:"id"`
	MachineID  int64  `json:"machineId"`
	Harness    string `json:"harness"`
	Label      string `json:"label"`
	Active     bool   `json:"active"`
	Configured bool   `json:"configured"`
}

func SummarizeConnection(c HarnessConnection, name string) ConnectionSummary {
	label := c.Label
	// Some adapters name an instance after its config directory or endpoint.
	if strings.ContainsAny(label, "/\\") {
		label = ""
	}
	return ConnectionSummary{ID: c.ID, MachineID: c.MachineID, Harness: c.Harness, Label: cmp.Or(label, name, c.Harness),
		Active: c.Active, Configured: c.Configured}
}

type ProjectGroupSummary struct {
	ID         int64          `json:"id"`
	Title      string         `json:"title"`
	ArchivedAt *time.Time     `json:"archivedAt"`
	Aliases    []ProjectAlias `json:"aliases"`
}

type GroupWorkspace struct {
	ConnectionID int64  `json:"connectionId"`
	WorkspaceID  string `json:"workspaceId"`
	MachineID    int64  `json:"machineId"`
	Title        string `json:"title"`
	Path         string `json:"path"`
	CatalogState string `json:"catalogState"`
	// BlockedReason: why the harness will not start a session in a listed
	// workspace ("" when nothing known stops it).
	BlockedReason string `json:"blockedReason"`
}

type GroupEditInput struct {
	ConnectionID    int64  `json:"connectionId"`
	WorkspaceID     string `json:"workspaceId"`
	TargetProjectID *int64 `json:"targetProjectId"`
	PreviewToken    string `json:"previewToken"`
}

type GroupEdit struct {
	Applied      bool           `json:"applied"`
	Workspace    GroupWorkspace `json:"workspace"`
	Source       MergeSource    `json:"source"`
	Target       *MergeSource   `json:"target"`
	NewTitle     string         `json:"newTitle,omitempty"`
	Blocked      *MergeBlock    `json:"blocked"`
	PreviewToken string         `json:"previewToken"`
}

type MergeSource struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type MergeBlock struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}
