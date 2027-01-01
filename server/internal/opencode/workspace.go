package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
)

func queryDirectory(dir string) string {
	return "?" + url.Values{"location[directory]": {dir}}.Encode()
}
func millis(i int64) *time.Time {
	if i <= 0 {
		return nil
	}
	t := time.UnixMilli(i).UTC()
	return &t
}

// globalProject is OpenCode's catch-all project for directories outside any
// repository it can identify.
const globalProject = "global"

// title names an unnamed project after its checkout: the last path segment,
// or parent/segment for a worktree-style layout (app/main).
func title(name, canonical string) string {
	if name != "" {
		return name
	}
	clean := path.Clean(canonical)
	base := path.Base(clean)
	if base == "/" || base == "." {
		return canonical
	}
	switch base {
	case "main", "master", "trunk":
		if parent := path.Base(path.Dir(clean)); parent != "/" && parent != "." {
			return parent + "/" + base
		}
	}
	return base
}

type wireProject struct {
	ID, Name, Canonical, Vcs string
	Icon                     json.RawMessage
	Time                     struct{ Created, Updated, Active, Archived int64 }
}

// Mirror OpenCode's explicit image, color, then discovered image priority.
// A malformed optional field must not break the workspace inventory.
func (p wireProject) icon() *execution.WorkspaceIcon {
	var icon struct{ Override, URL, Color string }
	if json.Unmarshal(p.Icon, &icon) != nil {
		return nil
	}
	if icon.Override != "" {
		icon.URL = icon.Override
	} else if icon.Color != "" {
		return &execution.WorkspaceIcon{Color: icon.Color}
	}
	if len(icon.URL) > 64<<10 || !strings.HasPrefix(icon.URL, "data:image/") {
		return nil
	}
	return &execution.WorkspaceIcon{Image: icon.URL}
}

// projects reads OpenCode's project inventory, archived included. It is a
// pure read: unlike location-scoped requests, it never resolves, persists
// or unarchives a project.
func (a *Adapter) projects(ctx context.Context) ([]wireProject, error) {
	var projects []wireProject
	if e := a.get(ctx, "/api/project?archived=true", &projects); e != nil {
		return nil, e
	}
	if projects == nil {
		return nil, errors.New("invalid OpenCode project inventory")
	}
	for _, p := range projects {
		if p.ID == "" || p.Canonical == "" || p.Time.Created <= 0 || p.Time.Updated <= 0 {
			return nil, errors.New("incomplete OpenCode project inventory")
		}
	}
	return projects, nil
}

// Workspaces lists OpenCode's project inventory. A project is importable
// when it is a version-controlled checkout OpenCode has not archived;
// plain directories (home, config, scratch) stay manual-bind only.
func (a *Adapter) Workspaces(ctx context.Context) ([]execution.WorkspaceInfo, error) {
	projects, err := a.projects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]execution.WorkspaceInfo, 0, len(projects))
	for _, p := range projects {
		out = append(out, a.workspace(p))
	}
	return out, nil
}

// workspace is the inventory row of a validated project (projects).
func (a *Adapter) workspace(p wireProject) execution.WorkspaceInfo {
	// A project binding pins the canonical checkout. Created worktrees
	// belong to its separate per-project inventory.
	return execution.WorkspaceInfo{
		ID: p.ID, Title: title(p.Name, p.Canonical), WorkspaceRoot: p.Canonical,
		ArchivedAt: millis(p.Time.Archived), CreatedAt: *millis(p.Time.Created), UpdatedAt: *millis(p.Time.Updated),
		ActiveAt:   millis(p.Time.Active),
		Importable: p.Vcs != "" && p.Time.Archived <= 0 && p.ID != globalProject,
		// Only a service on Stage's machine shares its filesystem.
		Local: a.local, Icon: p.icon(),
	}
}

// boundProject finds project in OpenCode's inventory and requires it to be
// unarchived.
func (a *Adapter) boundProject(ctx context.Context, project, dir string) (wireProject, error) {
	if dir == "" || project == "" {
		return wireProject{}, errors.New("choose a bound OpenCode project and directory")
	}
	projects, err := a.projects(ctx)
	if err != nil {
		return wireProject{}, err
	}
	i := slices.IndexFunc(projects, func(p wireProject) bool { return p.ID == project })
	if i < 0 {
		return wireProject{}, errors.New("OpenCode no longer lists this project. Refresh workspaces.")
	}
	if projects[i].Time.Archived > 0 {
		// Typed so a project action listing relays the reason (400).
		return wireProject{}, &execution.Invalid{Reason: "Archived in OpenCode. Unarchive it there, then refresh."}
	}
	return projects[i], nil
}

// verifyLocation confirms dir is the project's canonical checkout or one of
// its saved worktrees using only pure inventory reads. Location-scoped
// requests (location[directory], e.g. GET /api/location) resolve and persist
// the project in OpenCode, recreating it or clearing its archived time.
func (a *Adapter) verifyLocation(ctx context.Context, project, dir string) error {
	p, err := a.boundProject(ctx, project, dir)
	if err != nil || dir == p.Canonical {
		return err
	}
	trees, err := a.worktrees(ctx, project)
	if err != nil {
		return err
	}
	if !listed(trees, dir) {
		return errors.New("OpenCode resolved a different checkout or project. Verify its binding.")
	}
	return nil
}
func listed(trees []location, dir string) bool {
	return slices.ContainsFunc(trees, func(w location) bool { return w.Directory == dir })
}
func (a *Adapter) worktrees(ctx context.Context, project string) ([]location, error) {
	var trees []location
	if e := a.get(ctx, "/api/worktree?projectID="+url.QueryEscape(project), &trees); e != nil {
		return nil, e
	}
	if trees == nil || slices.ContainsFunc(trees, func(w location) bool { return w.Directory == "" }) {
		return nil, errors.New("invalid OpenCode worktree inventory")
	}
	return trees, nil
}

// verifyWorktree confirms a created worktree is in the project's inventory
// and the project is still listed and unarchived. A listed worktree passes
// verifyLocation, so the inventory is read once.
func (a *Adapter) verifyWorktree(ctx context.Context, project, dir string) error {
	trees, err := a.worktrees(ctx, project)
	if err != nil {
		return err
	}
	if !listed(trees, dir) {
		return errors.New("created workspace is missing from the OpenCode project inventory")
	}
	_, err = a.boundProject(ctx, project, dir)
	return err
}

var available = execution.Availability{Available: true}

func choice(id, label string) execution.Choice {
	return execution.Choice{ID: id, Label: label, Availability: available}
}
func (a *Adapter) Features(ctx context.Context) (execution.Capabilities, error) {
	contract, err := a.checkContract(ctx)
	if err != nil {
		return execution.Capabilities{}, err
	}
	return features(contract), nil
}

func features(contract serverContract) execution.Capabilities {
	ops := operations()
	if contract.rename {
		ops[execution.OpSessionRename] = available
	}
	if contract.location {
		ops[execution.OpWorkspaceAdd] = available
	}
	if contract.respond {
		ops[execution.OpRespond] = available
	}
	if contract.images {
		ops[execution.OpImages] = available
	}
	for _, op := range []execution.Op{execution.OpSend, execution.OpSteer, execution.OpQueue} {
		if contract.canDeliver(op) {
			ops[op] = available
		}
	}
	if contract.queueManage {
		ops[execution.OpQueueManage] = available
	}
	if contract.activity {
		ops[execution.OpActivity] = available
	}
	if contract.fsList {
		ops[execution.OpDirectoryBrowse] = available
	}
	return execution.Capabilities{Operations: ops, ModeLabel: "Agent", Options: launchOptions(),
		SecretRequests:   execution.Availability{Reason: "OpenCode reserves session and message IDs without a private run channel."},
		Actions:          append(sessionActions(contract), projectActions(contract)...),
		WorkspaceSources: []execution.WorkspaceSource{folderSource(contract.location)}}
}

// optionWorktree is the worktree launch option: OpenCode creates the
// worktree (POST /api/worktree) with its selected strategy and default
// base, and the session runs there.
const optionWorktree = "worktree"

func launchOptions() []execution.Option {
	off := execution.BoolValue(false)
	return []execution.Option{{ID: optionWorktree, Kind: execution.OptionBoolean, Label: "OpenCode worktree", Values: []execution.OptionValue{execution.BoolValue(true), off}, Default: &off, Fixed: true}}
}

// operations declares OpenCode's baseline capabilities.
func operations() map[execution.Op]execution.Availability {
	return map[execution.Op]execution.Availability{
		execution.OpLaunch: available, execution.OpStop: available, execution.OpReply: available, execution.OpAttention: available,
		execution.OpSend:            {Reason: sendUnavailable},
		execution.OpSteer:           {Reason: steerUnavailable},
		execution.OpQueue:           {Reason: queueUnavailable},
		execution.OpQueueManage:     {Reason: queueManageUnavailable},
		execution.OpQueueEdit:       {Reason: queueEditUnavailable},
		execution.OpQueueReorder:    {Reason: queueReorderUnavailable},
		execution.OpActivity:        {Reason: activityUnavailable},
		execution.OpImages:          {Reason: "Update OpenCode to attach images to prompts."},
		execution.OpRespond:         {Reason: respondUnavailable},
		execution.OpSessionRename:   {Reason: sessionRenameUnavailable},
		execution.OpWorkspaceAdd:    {Reason: workspaceAddUnavailable},
		execution.OpDirectoryBrowse: {Reason: directoryBrowseUnavailable},
		execution.OpSessionList:     available,
	}
}

type wireModel struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
	Variant    string `json:"variant,omitempty"`
}

const workspaceChanged = "OpenCode now opens a different project in this folder. Review the workspace before starting."

func (a *Adapter) FeaturesForWorkspace(ctx context.Context, project, dir string) (execution.Capabilities, error) {
	contract, err := a.checkContract(ctx)
	if err != nil {
		return execution.Capabilities{}, err
	}
	c := features(contract)
	c.Actions = projectActionStates(c.Actions, project)
	// An inventory can contain two project IDs for one directory. Session
	// creation accepts only the directory. Ask the same resolver as creation,
	// only after verifying the pin: location-scoped requests persist projects.
	if err := a.verifyLocation(ctx, project, dir); err != nil {
		return c, err
	}
	if contract.location {
		var loc wireLocation
		if err := a.get(ctx, "/api/location"+queryDirectory(dir), &loc); err != nil {
			return c, err
		}
		if loc.Directory != dir || loc.Project.ID == "" || loc.Project.Directory == "" || loc.Project.Canonical == "" {
			return c, errors.New("OpenCode returned an incomplete or different location")
		}
		if loc.Project.ID != project {
			c.Operations[execution.OpLaunch] = execution.Availability{Reason: workspaceChanged}
			if loc.Project.Canonical == dir && loc.Project.Directory == dir && loc.Project.ID != globalProject {
				c.ReplacementExternalID = loc.Project.ID
			}
			return c, nil
		}
	}
	c.Models, err = a.workspaceModels(ctx, dir)
	if err != nil {
		return c, err
	}
	var agents envelope[[]struct {
		ID, Name, Mode string
		Hidden         bool
	}]
	if e := a.get(ctx, "/api/agent"+queryDirectory(dir), &agents); e != nil {
		return c, e
	}
	if agents.Location.Directory != dir || agents.Data == nil {
		return c, errors.New("OpenCode returned an incomplete catalog or different location")
	}
	for _, ag := range agents.Data {
		if !ag.Hidden && (ag.Mode == "primary" || ag.Mode == "all") {
			c.Modes = append(c.Modes, choice(ag.ID, ag.Name))
		}
	}
	// OpenCode can serve a snapshot before its plugins finish loading.
	// Retry only valid snapshots with no enabled models, keeping the agent
	// list and the harness default available even if the catalog stays empty.
	for _, delay := range []time.Duration{100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, 650 * time.Millisecond} {
		if len(c.Models) > 0 {
			return c, nil
		}
		select {
		case <-ctx.Done():
			return c, ctx.Err()
		case <-time.After(delay):
		}
		// Recheck the inventory in case the project was archived during the wait.
		if err := a.verifyLocation(ctx, project, dir); err != nil {
			return c, err
		}
		c.Models, err = a.workspaceModels(ctx, dir)
		if err != nil {
			return c, err
		}
	}
	if len(c.Models) == 0 {
		c.ModelListEmptyReason = "No enabled models in this workspace."
	}
	return c, nil
}

func (a *Adapter) workspaceModels(ctx context.Context, dir string) ([]execution.Model, error) {
	var snapshot envelope[[]struct {
		ID, ProviderID, Name string
		Enabled              bool
		Variants             []struct{ ID string }
	}]
	if err := a.get(ctx, "/api/model"+queryDirectory(dir), &snapshot); err != nil {
		return nil, err
	}
	if snapshot.Location.Directory != dir || snapshot.Data == nil {
		return nil, errors.New("OpenCode returned an incomplete catalog or different location")
	}
	var models []execution.Model
	for _, m := range snapshot.Data {
		if !m.Enabled {
			continue
		}
		if m.ID == "" || m.ProviderID == "" {
			return nil, errors.New("invalid OpenCode model identity")
		}
		model := execution.Model{Choice: choice(m.ProviderID+"/"+m.ID, m.Name), Group: m.ProviderID}
		if len(m.Variants) > 0 {
			opt := execution.Option{ID: "variant", Kind: execution.OptionChoice, Label: "Variant"}
			for _, v := range m.Variants {
				opt.Values = append(opt.Values, execution.StringValue(v.ID))
			}
			model.Options = []execution.Option{opt}
		}
		models = append(models, model)
	}
	return models, nil
}

func selection(c execution.Capabilities, in execution.Intent) (*wireModel, error) {
	reject := func(s string) error { return &execution.Rejected{Reason: s} }
	if launch, ok := c.Operations[execution.OpLaunch]; ok && !launch.Available {
		return nil, reject(launch.Reason)
	}
	var launch, modelOpts []execution.ModelOption
	for _, o := range in.Config.Options {
		if o.ID == optionWorktree {
			launch = append(launch, o)
		} else {
			modelOpts = append(modelOpts, o)
		}
	}
	if err := (execution.Capabilities{Options: c.Options}).ValidateConfig(execution.Config{Options: launch}); err != nil {
		return nil, reject(err.Error())
	}
	if images := c.Operations[execution.OpImages]; len(in.Images) > 0 && !images.Available {
		return nil, reject(images.Reason)
	}
	for _, img := range in.Images {
		if len(img.Data) == 0 || !slices.Contains(contract.AttachmentMimeTypes, img.MimeType) {
			return nil, reject(fmt.Sprintf("Attachment %q is not a supported image.", img.Name))
		}
	}
	if in.Config.Permission != "" {
		return nil, reject("Use the selected OpenCode agent's permission policy.")
	}
	if ag := in.Config.Mode; ag != "" && !slices.ContainsFunc(c.Modes, func(v execution.Choice) bool { return v.ID == ag }) {
		return nil, reject("Choose an available primary OpenCode agent.")
	}
	if in.Config.Model == "" {
		if len(modelOpts) > 0 {
			return nil, reject("Select a model before choosing its variant.")
		}
		return nil, nil
	}
	i := slices.IndexFunc(c.Models, func(m execution.Model) bool { return m.ID == in.Config.Model })
	if i < 0 {
		return nil, reject("Choose a model available in this OpenCode workspace.")
	}
	provider, id, _ := strings.Cut(c.Models[i].ID, "/")
	ref := &wireModel{ID: id, ProviderID: provider}
	for _, opt := range modelOpts {
		if ref.Variant != "" || opt.ID != "variant" || opt.Value.IsBool || opt.Value.Str == "" || !slices.ContainsFunc(c.Models[i].Options, func(v execution.Option) bool { return v.ID == opt.ID && slices.Contains(v.Values, opt.Value) }) {
			return nil, reject(fmt.Sprintf("OpenCode model option %q is unavailable in this workspace.", opt.ID))
		}
		ref.Variant = opt.Value.Str
	}
	return ref, nil
}
