package agenttools

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func secretInput(name string) any {
	switch name {
	case "request_secret":
		return new(RequestSecretArgs)
	case "run_with_secret":
		return new(RunWithSecretArgs)
	case "get_secret_request":
		return new(GetSecretRequestArgs)
	}
	return nil
}

// The schema generator makes pointers and slices nullable. The agent API
// requires omission of optional fields and an explicit array, even if empty.
func secretSchema(s *jsonschema.Schema) {
	caller := s.Properties["callerSession"]
	caller.Type, caller.Types = "object", nil
	if cmd := s.Properties["command"]; cmd != nil {
		cmd.Type, cmd.Types = "object", nil
		args := cmd.Properties["args"]
		args.Type, args.Types = "array", nil
	}
	if wait := s.Properties["waitSeconds"]; wait != nil {
		wait.Minimum, wait.Maximum = new(float64(0)), new(float64(25))
	}
}

// Reject ambiguous input before the SDK normalizes JSON or echoes
// unexpected property names in schema diagnostics.
func secretArguments(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.GetParams().(*mcp.CallToolParamsRaw)
		if method != "tools/call" || !ok {
			return next(ctx, method, req)
		}
		input := secretInput(call.Name)
		if input == nil || validSecretArguments(call.Arguments, input) {
			return next(ctx, method, req)
		}
		res := &mcp.CallToolResult{}
		res.SetError(errors.New("secret_invalid: public proposal fields only"))
		return res, nil
	}
}

func validSecretArguments(data []byte, input any) bool {
	if len(data) > 64<<10 || json.Unmarshal(data, input, json.RejectUnknownMembers(true)) != nil {
		return false
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		t, err := dec.ReadToken()
		if err == io.EOF {
			return true
		}
		if err != nil || t.Kind() == 'n' {
			return false
		}
	}
}

type SecretScope struct {
	TaskID        int64                `json:"taskId" jsonschema:"callerTaskId from get_context"`
	Attempt       int                  `json:"attempt" jsonschema:"launchAttempt from get_context"`
	CallerSession *contract.SessionRef `json:"callerSession,omitempty"`
}

type RequestSecretArgs struct {
	SecretScope
	client.SecretRequest
}

type RunWithSecretArgs struct {
	SecretScope
	Ref     string               `json:"ref"`
	Command client.SecretCommand `json:"command"`
}

type GetSecretRequestArgs struct {
	SecretScope
	Ref         string `json:"ref"`
	WaitSeconds int    `json:"waitSeconds,omitempty" jsonschema:"0 to 25, returns current status on timeout"`
}

func (o *Ops) secretCaller(ctx context.Context, a SecretScope) (*contract.SessionRef, error) {
	c, err := o.caller(ctx, CallerArgs{CallerSession: a.CallerSession})
	if err != nil || c.Session == nil {
		return nil, errors.New("session_unavailable: supply the current caller session")
	}
	return c.Session, nil
}

func (o *Ops) RequestSecret(ctx context.Context, a RequestSecretArgs) (client.SecretStatus, error) {
	c, err := o.secretCaller(ctx, a.SecretScope)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return o.Client.RequestSecret(ctx, a.TaskID, a.Attempt, c, a.SecretRequest)
}

func (o *Ops) RunWithSecret(ctx context.Context, a RunWithSecretArgs) (client.SecretStatus, error) {
	c, err := o.secretCaller(ctx, a.SecretScope)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return o.Client.RunWithSecret(ctx, a.TaskID, a.Attempt, c, a.Ref, a.Command)
}

func (o *Ops) GetSecretRequest(ctx context.Context, a GetSecretRequestArgs) (client.SecretStatus, error) {
	c, err := o.secretCaller(ctx, a.SecretScope)
	if err != nil {
		return client.SecretStatus{}, err
	}
	return o.Client.GetSecretRequest(ctx, a.TaskID, a.Attempt, c, a.Ref, a.WaitSeconds)
}
