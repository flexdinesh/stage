// Package secret is the secret capability (docs/reference/secret.md, ADR
// 0046): a program uses a private value the owner gives, and the agent never
// sees it. Only public metadata passes here.
package secret

import (
	"bytes"
	"context"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"slices"

	"github.com/flexdinesh/stage/server/internal/capability"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const route = "/api/tasks/{id}/attempts/{attempt}/secret-requests"

// Capability declares secret.
var Capability = capability.Capability{
	Name:    "secret",
	Summary: "let a program use a private value you never see",
	Help:    help,
	Run:     run,
	Operations: []capability.Operation{
		{
			Verb: "request", Effect: capability.Write, Runner: true,
			Route: "POST " + route, Formerly: []string{"request_secret"}, Check: check[RequestArgs], Handler: handle(Request),
			Description: "Ask the owner in Stage for one-time input on this launch, only when context_show reports secretRequestsAvailable. Public metadata only, never a secret. Include the exact enabled command (absolute executable, ordered args, absolute dir) for a single review or omit it for supply only. Retry unchanged with the same requestId. Not for a command that needs root or asks for a password: exec_run.",
		},
		{
			Verb: "run", Effect: capability.Write, Runner: true,
			Route: "POST " + route + "/{ref}/propose", Formerly: []string{"run_with_secret"}, Check: check[RunArgs], Handler: handle(Run),
			Description: "Propose the exact enabled command for a ready ref. Requires fresh owner approval. Retry only the identical command on this ref. No secret input or command output.",
		},
		{
			Verb: "status", Effect: capability.Read, Runner: true,
			Route: "GET " + route + "/{ref}", Formerly: []string{"get_secret_request"}, Check: check[StatusArgs], Handler: handle(Status),
			Description: "Read ref, state and expiry only. Wait up to 25 seconds for a change. Never repeat a use after an unknown outcome.",
		},
	},
}

// handle is capability.Handle with a schema that says what check refuses:
// optional fields are left out, never null.
func handle[In, Out any](fn func(context.Context, *capability.API, In) (Out, error)) capability.Handler {
	input := capability.InputSchema[In]()
	noNulls(input)
	if wait := input.Properties["waitSeconds"]; wait != nil {
		wait.Minimum, wait.Maximum = new(float64(0)), new(float64(25))
	}
	return func(s *mcp.Server, api *capability.API, tool *mcp.Tool) {
		tool.InputSchema = input
		capability.AddTool(s, api, tool, func(ctx context.Context, in In) (Out, error) { return fn(ctx, api, in) })
	}
}

func noNulls(s *jsonschema.Schema) {
	if i := slices.Index(s.Types, "null"); i >= 0 && len(s.Types) == 2 {
		s.Type, s.Types = s.Types[1-i], nil
	}
	for _, p := range s.Properties {
		noNulls(p)
	}
}

// check refuses ambiguous input (unknown or repeated fields, nulls, over 64
// KiB) without naming what it found: it may hold a secret.
func check[In any](data stdjson.RawMessage) error {
	invalid := errors.New("secret_invalid: public proposal fields only")
	if len(data) > 64<<10 || json.Unmarshal(data, new(In), json.RejectUnknownMembers(true)) != nil {
		return invalid
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		t, err := dec.ReadToken()
		if err == io.EOF {
			return nil
		}
		if err != nil || t.Kind() == 'n' {
			return invalid
		}
	}
}

// Scope names the launch a request belongs to. The server checks that it is
// the caller's.
type Scope struct {
	TaskID        *int64               `json:"taskId,omitempty" jsonschema:"callerTaskId from context_show; omitted = your session's task"`
	Attempt       *int                 `json:"attempt,omitempty" jsonschema:"launchAttempt from context_show; omitted = the current one"`
	CallerSession *contract.SessionRef `json:"callerSession,omitempty"`
}

// launch is a resolved Scope.
type launch struct {
	task    int64
	attempt int
	caller  *contract.SessionRef
}

// resolve fills what a leaves out from the caller session's current launch.
// Without one there is no request.
func (a Scope) resolve(ctx context.Context, api *capability.API) (launch, error) {
	c, _, err := api.ResolveCaller(ctx, capability.CallerArgs{CallerSession: a.CallerSession})
	if err != nil || c.Session == nil {
		return launch{}, errors.New("session_unavailable: supply the current caller session")
	}
	l := launch{caller: c.Session}
	if a.TaskID == nil || a.Attempt == nil {
		cx, err := api.Client.SessionContext(ctx, *c.Session)
		if err != nil || cx.Task == nil || cx.Task.LaunchAttempt < 1 || a.TaskID != nil && *a.TaskID != cx.Task.ID {
			return launch{}, errors.New("session_unavailable: no current launch attempt for this session, see context_show")
		}
		l.task, l.attempt = cx.Task.ID, cx.Task.LaunchAttempt
	}
	if a.TaskID != nil {
		l.task = *a.TaskID
	}
	if a.Attempt != nil {
		l.attempt = *a.Attempt
	}
	return l, nil
}

// RequestArgs is secret_request.
type RequestArgs struct {
	Scope
	client.SecretRequest
}

func Request(ctx context.Context, api *capability.API, a RequestArgs) (client.SecretStatus, error) {
	l, err := a.resolve(ctx, api)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return api.Client.RequestSecret(ctx, l.task, l.attempt, l.caller, a.SecretRequest)
}

// RunArgs is secret_run.
type RunArgs struct {
	Scope
	Ref     string               `json:"ref" jsonschema:"ref from secret_request"`
	Command client.SecretCommand `json:"command"`
}

func Run(ctx context.Context, api *capability.API, a RunArgs) (client.SecretStatus, error) {
	l, err := a.resolve(ctx, api)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return api.Client.RunWithSecret(ctx, l.task, l.attempt, l.caller, a.Ref, a.Command)
}

// StatusArgs is secret_status.
type StatusArgs struct {
	Scope
	Ref         string `json:"ref" jsonschema:"ref from secret_request"`
	WaitSeconds int    `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

func Status(ctx context.Context, api *capability.API, a StatusArgs) (client.SecretStatus, error) {
	l, err := a.resolve(ctx, api)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return api.Client.GetSecretRequest(ctx, l.task, l.attempt, l.caller, a.Ref, a.WaitSeconds)
}
