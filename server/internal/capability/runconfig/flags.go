package runconfig

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/contract"
)

// Flags are the run configuration flags of task and schedule create and edit.
type Flags struct {
	connection                         int64
	workspace                          string
	executionConfig                    *Input
	project, title, prompt, promptFile string
	images                             capability.Texts
	clearConfig                        bool // --execution-config null (edit only)
	noConnection                       bool // --no-connection (edit only)
}

// removedConfigFlags are the T3 model flags removed with API v8.
var removedConfigFlags = []string{"provider", "model", "effort", "option", "runtime", "mode"}

// RemovedWorkspaceFlags registers the Stage worktree flags removed with API
// v8 as flags that fail: a worktree, its base ref and branch are harness
// launch options.
func RemovedWorkspaceFlags(c *capability.Command, names ...string) {
	for _, name := range names {
		c.Flags.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed; set the harness's launch options (worktree, baseRef, branch where it declares them) in --execution-config; harness models --connection ID shows them", name)
		})
	}
}

// inputFlag registers --execution-config.
func (f *Flags) inputFlag(c *capability.Command) {
	c.Flags.Func("execution-config", "harness configuration as JSON (null clears it on edit)", func(raw string) error {
		if strings.TrimSpace(raw) == "null" {
			f.executionConfig, f.clearConfig = nil, true
			return nil
		}
		var cfg Input
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return err
		}
		if !json.Valid([]byte(raw)) {
			return fmt.Errorf("expected one configuration object")
		}
		f.executionConfig, f.clearConfig = &cfg, false
		return nil
	})
}

// Register registers the flags.
func (f *Flags) Register(c *capability.Command) {
	f.inputFlag(c)
	c.Flags.Int64Var(&f.connection, "connection", 0, "destination connection ID (omit to plan backlog with no harness)")
	c.Flags.StringVar(&f.workspace, "workspace-id", "", "exact workspace ID from project list (empty clears it on edit)")
	c.Flags.BoolVar(&f.noConnection, "no-connection", false, "edit: remove the harness, its workspace and execution config (a schedule must be paused)")
	RetiredDestinationFlag(c, "binding")
	c.Flags.StringVar(&f.project, "project", "", "project id or title")
	c.Flags.StringVar(&f.title, "title", "", "title")
	c.Flags.StringVar(&f.prompt, "prompt", "", "prompt text (- = stdin)")
	c.Flags.StringVar(&f.promptFile, "prompt-file", "", "read the prompt from a file")
	c.Flags.Var(&f.images, "image", "image file (repeatable; on edit, added to the current images)")
	RemovedWorkspaceFlags(c, "workspace", "base-ref", "branch", "base")
	for _, name := range removedConfigFlags {
		c.Flags.Func(name, "removed", func(string) error {
			return fmt.Errorf("--%s was removed; use --connection ID --execution-config JSON", name)
		})
	}
}

// readPrompt resolves --prompt (- = stdin) and --prompt-file.
func (f *Flags) readPrompt(c *capability.Command) (string, bool, error) {
	switch {
	case c.Given("prompt-file"):
		b, err := os.ReadFile(f.promptFile)
		return string(b), true, err
	case c.Given("prompt") && f.prompt == "-":
		b, err := io.ReadAll(c.Stdin)
		return string(b), true, err
	case c.Given("prompt"):
		return f.prompt, true, nil
	}
	return "", false, nil
}

// Create is the configuration of a new task or schedule, once parsed.
func (f *Flags) Create(c *capability.Command) (Args, error) {
	prompt, _, err := f.readPrompt(c)
	if err != nil {
		return Args{}, err
	}
	if strings.TrimSpace(f.title) == "" {
		return Args{}, capability.Usagef("--title is required")
	}
	if f.noConnection {
		return Args{}, capability.Usagef("--no-connection removes a harness on edit; omit --connection here to plan with no harness")
	}
	if f.clearConfig {
		return Args{}, capability.Usagef("--execution-config null clears a configuration on edit; omit it here for the defaults")
	}
	if c.Given("workspace-id") && f.workspace == "" {
		return Args{}, capability.Usagef("--workspace-id requires a workspace ID from project list")
	}
	return Args{
		ConnectionID: f.connection, WorkspaceID: capability.IfGiven(c, "workspace-id", f.workspace), ExecutionConfig: f.executionConfig, Project: f.project, Title: f.title, Prompt: prompt,
		ImagePaths: f.images,
	}, nil
}

// Edit is the change to task or schedule id, once parsed.
func (f *Flags) Edit(c *capability.Command, id int64) (Edit, error) {
	prompt, promptSet, err := f.readPrompt(c)
	if err != nil {
		return Edit{}, err
	}
	connection, err := c.ClearableID("connection", f.connection, f.noConnection)
	if err != nil {
		return Edit{}, err
	}
	a := Edit{
		ID: id, Project: capability.IfGiven(c, "project", f.project), Title: capability.IfGiven(c, "title", f.title),
		ImagePaths: f.images, ConnectionID: connection,
	}
	if f.clearConfig {
		a.ExecutionConfig = contract.Optional[Input]{Set: true, Null: true}
	} else if f.executionConfig != nil {
		a.ExecutionConfig = contract.Optional[Input]{Set: true, V: *f.executionConfig}
	}
	if c.Given("workspace-id") {
		a.WorkspaceID = contract.Optional[string]{Set: true, Null: f.workspace == "", V: f.workspace}
	}
	if promptSet {
		a.Prompt = &prompt
	}
	return a, nil
}

// RetiredDestinationFlag registers name as a flag that fails: a destination
// is a connection and a workspace.
func RetiredDestinationFlag(c *capability.Command, name string) {
	c.Flags.Func(name, "retired", func(string) error {
		return fmt.Errorf("--%s was retired. Choose the connection and --workspace-id from project list", name)
	})
}
