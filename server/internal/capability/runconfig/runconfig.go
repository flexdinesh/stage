// Package runconfig is the run configuration a task or a schedule takes: where
// it launches, with what, its prompt and images. The task and schedule
// capabilities share it, over MCP and the CLI.
package runconfig

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/google/jsonschema-go/jsonschema"
)

// Input keeps JSON string and boolean option values distinct on the MCP wire.
type Input struct {
	Model   string `json:"model,omitempty"`
	Options []struct {
		ID    string `json:"id"`
		Value any    `json:"value" jsonschema:"a value the connection declares in harness_models (harness-wide options and the model's own): one of a choice's values, true or false for a boolean, any text for a text option (e.g. a worktree base ref)"`
	} `json:"options,omitempty"`
	Permission string `json:"permission,omitempty"`
	Mode       string `json:"mode,omitempty"`
}

func (in Input) Config() (execution.Config, error) {
	c := execution.Config{Model: in.Model, Permission: in.Permission, Mode: in.Mode}
	seen := map[string]bool{}
	for _, o := range in.Options {
		if o.ID == "" || seen[o.ID] {
			return c, errors.New("each model option needs one distinct id")
		}
		seen[o.ID] = true
		var value execution.OptionValue
		switch v := o.Value.(type) {
		case string:
			value = execution.StringValue(v)
		case bool:
			value = execution.BoolValue(v)
		default:
			return c, fmt.Errorf("model option %s requires a string or boolean", o.ID)
		}
		c.Options = append(c.Options, execution.ModelOption{ID: o.ID, Value: value})
	}
	return c, nil
}

// Schemas are the input schemas of this package's field types, for
// capability.Handle: an edit's executionConfig also takes null, which clears
// the stored configuration.
var Schemas = capability.Schemas{
	reflect.TypeFor[contract.Optional[Input]](): func() *jsonschema.Schema {
		s, err := jsonschema.For[Input](nil)
		if err != nil {
			panic(fmt.Sprintf("run configuration schema: %v", err))
		}
		s.Type, s.Types = "", []string{"object", "null"}
		return s
	}(),
}

// DestinationHelp says how to choose where work launches.
const DestinationHelp = "select connectionId and workspaceId from project_list, or use stage project list to find values for --connection and --workspace-id"

// ValidateWorkspace refuses an empty workspaceId.
func ValidateWorkspace(workspaceID *string) error {
	if workspaceID == nil {
		return nil
	}
	if *workspaceID == "" {
		return fmt.Errorf("workspaceId is empty, %s", DestinationHelp)
	}
	return nil
}

// Capabilities are what a connection offers, in one workspace when given.
func Capabilities(ctx context.Context, api *capability.API, connectionID int64, workspaceID *string) (execution.Capabilities, error) {
	if workspaceID != nil {
		return api.Client.DestinationCapabilities(ctx, connectionID, *workspaceID)
	}
	return api.Client.Capabilities(ctx, connectionID)
}

// Args is the run configuration of a new task or schedule.
type Args struct {
	ConnectionID    int64    `json:"connectionId,omitempty" jsonschema:"destination connection from project_list; required with workspaceId. Omit it to plan backlog with no harness: any agent can claim it, and Start needs a connection and workspace first"`
	WorkspaceID     *string  `json:"workspaceId,omitempty" jsonschema:"exact destination workspace on the selected connection from project_list, including unbound workspaces"`
	ExecutionConfig *Input   `json:"executionConfig,omitempty" jsonschema:"the selected connection's model, options, permission and mode from harness_models; options include the harness's launch options (a worktree, its base ref or branch where the harness declares them), and an option left out takes its declared default; omitted = the connection's pinned model when the workspace offers it, else the harness defaults"`
	Project         string   `json:"project,omitempty" jsonschema:"Stage project id or unambiguous exact title; optional with workspaceId. Sets historical context and can use the caller's Stage project for backlog"`
	Title           string   `json:"title" jsonschema:"short task title"`
	Prompt          string   `json:"prompt,omitempty" jsonschema:"the full prompt the agent session starts with; self-contained. Optional: a launch with no prompt sends the title"`
	ImagePaths      []string `json:"imagePaths,omitempty" jsonschema:"local image files (png/jpeg/gif/webp) sent with the prompt; stdio/CLI only. At most 8 images in all (attachmentIds, imagePaths, images)"`
	Images          []Image  `json:"images,omitempty" jsonschema:"inline images sent with the prompt (any transport); uploaded first, like imagePaths"`
	AttachmentIDs   []int64  `json:"attachmentIds,omitempty" jsonschema:"staged upload ids (POST /api/uploads) to attach, before imagePaths and images"`
}

// Image is an inline image, staged through POST /api/uploads.
type Image struct {
	Name     string `json:"name,omitempty" jsonschema:"file name (default image.<subtype>)"`
	MimeType string `json:"mimeType" jsonschema:"image/png | image/jpeg | image/gif | image/webp; must match the data"`
	Data     string `json:"data" jsonschema:"standard base64 of the image bytes (at most 10 MB decoded)"`
}

// decode validates the image as POST /api/uploads would.
func (in Image) decode() (string, []byte, error) {
	if !slices.Contains(contract.AttachmentMimeTypes, in.MimeType) {
		return "", nil, fmt.Errorf("unsupported image mimeType %q (want %s)", in.MimeType, strings.Join(contract.AttachmentMimeTypes, ", "))
	}
	if len(in.Data) > base64.StdEncoding.EncodedLen(contract.MaxAttachmentBytes) {
		return "", nil, errors.New("image is larger than 10 MB")
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		return "", nil, fmt.Errorf("image data is not valid base64: %w", err)
	}
	if len(data) == 0 {
		return "", nil, errors.New("image is empty")
	}
	if len(data) > contract.MaxAttachmentBytes {
		return "", nil, errors.New("image is larger than 10 MB")
	}
	if got := http.DetectContentType(data); got != in.MimeType {
		return "", nil, fmt.Errorf("image data is %s, not mimeType %s", got, in.MimeType)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "image." + strings.TrimPrefix(in.MimeType, "image/")
	}
	return name, data, nil
}

// Resolved is Args resolved against the API.
type Resolved struct {
	ConnectionID  int64
	WorkspaceID   string
	Config        *execution.Config
	ProjectID     int64
	AttachmentIDs []int64
}

// uploadImages stages local and inline images and returns their attachment
// ids (paths first). kept counts the other images toward the limit; every
// image is checked before any upload.
func uploadImages(ctx context.Context, api *capability.API, paths []string, images []Image, kept int) ([]int64, error) {
	if len(paths) == 0 && len(images) == 0 {
		return nil, nil
	}
	if kept+len(paths)+len(images) > contract.MaxTaskAttachments {
		return nil, fmt.Errorf("at most %d images", contract.MaxTaskAttachments)
	}
	if len(paths) > 0 && !api.LocalFiles {
		return nil, errors.New("imagePaths needs local file access: use images (inline base64), the stdio MCP server (`stage mcp`) or the CLI")
	}
	type upload struct {
		name string
		data []byte
	}
	inline := make([]upload, 0, len(images))
	for i, img := range images {
		name, data, err := img.decode()
		if err != nil {
			return nil, fmt.Errorf("images[%d]: %w", i, err)
		}
		inline = append(inline, upload{name, data})
	}
	ids := make([]int64, 0, len(paths)+len(images))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		att, err := api.Client.Upload(ctx, filepath.Base(p), data)
		if err != nil {
			return nil, fmt.Errorf("upload %s: %w", p, err)
		}
		ids = append(ids, att.ID)
	}
	for i, img := range inline {
		att, err := api.Client.Upload(ctx, img.name, img.data)
		if err != nil {
			return nil, fmt.Errorf("upload images[%d]: %w", i, err)
		}
		ids = append(ids, att.ID)
	}
	return ids, nil
}

// Resolve checks a new task's or schedule's configuration for caller c and
// uploads its images.
func Resolve(ctx context.Context, api *capability.API, a Args, c agentctx.Caller, needsDestination bool) (Resolved, error) {
	rc := Resolved{ConnectionID: a.ConnectionID}
	if err := ValidateWorkspace(a.WorkspaceID); err != nil {
		return rc, err
	}
	if needsDestination && a.WorkspaceID == nil {
		return rc, fmt.Errorf("launch destination required: %s", DestinationHelp)
	}
	if a.WorkspaceID != nil {
		rc.WorkspaceID = *a.WorkspaceID
	}
	if rc.ConnectionID < 0 || rc.ConnectionID == 0 && a.WorkspaceID != nil {
		return rc, fmt.Errorf("connectionId is required with workspaceId: %s", DestinationHelp)
	}
	if rc.ConnectionID == 0 {
		// No harness: backlog any agent can claim (ADR 0019). The caller's
		// connection is not borrowed.
		if a.ExecutionConfig != nil {
			return rc, fmt.Errorf("executionConfig needs a connectionId: %s", DestinationHelp)
		}
		p, _, err := agentctx.ResolveProject(ctx, api.Client, c, a.Project)
		if err != nil {
			return rc, fmt.Errorf("%w, or %s", err, DestinationHelp)
		}
		rc.ProjectID = p.ID
		uploaded, err := uploadImages(ctx, api, a.ImagePaths, a.Images, len(a.AttachmentIDs))
		if len(a.AttachmentIDs)+len(uploaded) > 0 {
			rc.AttachmentIDs = append(slices.Clone(a.AttachmentIDs), uploaded...)
		}
		return rc, err
	}
	if a.WorkspaceID == nil || strings.TrimSpace(a.Project) != "" {
		p, _, err := agentctx.ResolveProject(ctx, api.Client, c, a.Project)
		if err != nil {
			return rc, fmt.Errorf("%w, or %s", err, DestinationHelp)
		}
		rc.ProjectID = p.ID
	}
	conns, err := api.Client.Connections(ctx)
	if err != nil {
		return rc, err
	}
	i := slices.IndexFunc(conns, func(c contract.HarnessConnection) bool { return c.ID == rc.ConnectionID })
	if i < 0 {
		return rc, fmt.Errorf("connection %d is unavailable, %s", rc.ConnectionID, DestinationHelp)
	}
	conn := conns[i]
	if !conn.Active {
		return rc, fmt.Errorf("connection %d was replaced, %s", rc.ConnectionID, DestinationHelp)
	}
	// Without a model choice, a new task starts with its connection's pinned model and options, when its destination offers them.
	pin := conn.NewTaskConfig
	config := execution.Config{}
	if a.ExecutionConfig != nil {
		config, err = a.ExecutionConfig.Config()
		if err != nil {
			return rc, err
		}
	}
	var caps *execution.Capabilities
	if pin != nil && config.Model == "" {
		f, err := Capabilities(ctx, api, rc.ConnectionID, a.WorkspaceID)
		if err != nil {
			return rc, err
		}
		caps = &f
		if f.ValidateConfig(execution.Config{Model: pin.Model, Options: pin.Options}) != nil {
			pin = nil
		}
	}
	if pin != nil && config.Model == "" {
		config.Model = pin.Model
		for _, o := range pin.Options {
			if _, set := config.Lookup(o.ID); !set {
				config.Options = append(config.Options, o)
			}
		}
	}
	rc.Config = &config
	images := len(a.AttachmentIDs)+len(a.ImagePaths)+len(a.Images) > 0
	if config.Model != "" || config.Mode != "" || config.Permission != "" || len(config.Options) > 0 || images {
		if caps == nil {
			f, err := Capabilities(ctx, api, rc.ConnectionID, a.WorkspaceID)
			if err != nil {
				return rc, err
			}
			caps = &f
		}
		if err := caps.ValidateConfig(config); err != nil {
			return rc, err
		}
		if images {
			if err := execution.RequireAvailable("images", caps.Operations[execution.OpImages]); err != nil {
				return rc, err
			}
		}
	}
	uploaded, err := uploadImages(ctx, api, a.ImagePaths, a.Images, len(a.AttachmentIDs))
	if len(a.AttachmentIDs)+len(uploaded) > 0 {
		rc.AttachmentIDs = append(slices.Clone(a.AttachmentIDs), uploaded...)
	}
	return rc, err
}

// Edit changes a run configuration (nil = unchanged). Outside backlog only
// a task's title changes.
type Edit struct {
	ConnectionID    contract.Optional[int64]  `json:"connectionId,omitzero" jsonschema:"destination connection from project_list; null removes the harness, its workspace and executionConfig (backlog any agent can claim; a schedule must be paused)"`
	WorkspaceID     contract.Optional[string] `json:"workspaceId,omitzero" jsonschema:"exact destination workspace from project_list; null clears the pin"`
	ExecutionConfig contract.Optional[Input]  `json:"executionConfig,omitzero" jsonschema:"replaces the stored model, options, permission and mode (harness_models); null clears it (the harness defaults)"`
	ID              int64                     `json:"id"`
	Project         *string                   `json:"project,omitempty" jsonschema:"move to project (id or title)"`
	Title           *string                   `json:"title,omitempty"`
	Prompt          *string                   `json:"prompt,omitempty"`
	// Images: the result is attachmentIds (else the current images) then
	// imagePaths then images, sent as the exact set (PATCH attachmentIds).
	AttachmentIDs *[]int64 `json:"attachmentIds,omitempty" jsonschema:"the exact images to keep: ids from the current attachments (task_show or schedule_show) or staged uploads; current images not listed are deleted; [] removes all. Omitted keeps the current images"`
	ImagePaths    []string `json:"imagePaths,omitempty" jsonschema:"local image files added after the kept images; stdio/CLI only"`
	Images        []Image  `json:"images,omitempty" jsonschema:"inline images added after the kept images (any transport). At most 8 images in all"`
}

// imagePatch is the attachmentIds a's image fields send (set=false: none);
// current reads the stored images when attachmentIds is omitted.
func imagePatch(ctx context.Context, api *capability.API, a Edit, current func() ([]contract.Attachment, error)) ([]int64, bool, error) {
	if a.AttachmentIDs == nil && len(a.ImagePaths) == 0 && len(a.Images) == 0 {
		return nil, false, nil
	}
	ids := []int64{}
	if a.AttachmentIDs != nil {
		ids = append(ids, *a.AttachmentIDs...)
	} else {
		atts, err := current()
		if err != nil {
			return nil, false, err
		}
		for _, att := range atts {
			ids = append(ids, att.ID)
		}
	}
	added, err := uploadImages(ctx, api, a.ImagePaths, a.Images, len(ids))
	return append(ids, added...), true, err
}

// Patch is the REST patch of an edit; current reads the stored images.
func Patch(ctx context.Context, api *capability.API, a Edit, current func() ([]contract.Attachment, error)) (client.Patch, error) {
	p := client.Patch{}
	if a.ConnectionID.Set {
		p["connectionId"] = a.ConnectionID.Ptr()
	}
	if a.WorkspaceID.Set {
		p["workspaceId"] = a.WorkspaceID.Ptr()
	} else if a.ConnectionID.Null {
		p["workspaceId"] = nil
	}
	if a.Project != nil {
		pr, _, err := agentctx.ResolveProject(ctx, api.Client, agentctx.Caller{}, *a.Project)
		if err != nil {
			return nil, err
		}
		p["projectId"] = pr.ID
	}
	if a.ExecutionConfig.Null {
		p["executionConfig"] = nil
	} else if a.ExecutionConfig.Set {
		cfg, err := a.ExecutionConfig.V.Config()
		if err != nil {
			return nil, err
		}
		// The API validates against the destination resolved for this edit.
		p["executionConfig"] = cfg
	}
	if a.Title != nil {
		p["title"] = *a.Title
	}
	if a.Prompt != nil {
		p["prompt"] = *a.Prompt
	}
	ids, set, err := imagePatch(ctx, api, a, current)
	if err != nil {
		return nil, err
	}
	if set {
		p["attachmentIds"] = ids
	}
	return p, nil
}
