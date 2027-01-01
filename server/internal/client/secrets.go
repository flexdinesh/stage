package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/google/uuid"
)

// Only the public proposal and receipt travel on agent transports.
type SecretCommand struct {
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	Dir        string   `json:"dir"`
}

type SecretRequest struct {
	RequestID string         `json:"requestId" jsonschema:"fresh lowercase UUID, reuse only for an identical retry"`
	Key       string         `json:"key" jsonschema:"public label, never a value"`
	Purpose   string         `json:"purpose" jsonschema:"public reason for this use"`
	Command   *SecretCommand `json:"command,omitempty"`
}

type SecretStatus struct {
	Ref     string    `json:"ref"`
	State   string    `json:"state"`
	Expires time.Time `json:"expires"`
}

func canonicalUUID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

var errSecretInvalid = errors.New("secret_invalid")
var errSecretUncertain = errors.New("secret_uncertain: check status before taking further action")

// Never forward upstream diagnostics, response bodies or redirects to a tool.
func (c Client) secretCall(ctx context.Context, id int64, attempt int, caller *contract.SessionRef, suffix string, body, out any) error {
	if id < 1 || attempt < 1 || caller == nil {
		return errSecretInvalid
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	h := *c.HTTP
	h.CheckRedirect = rejectRedirect
	c.HTTP = &h
	path := taskPath(id, fmt.Sprintf("attempts/%d/secret-requests%s", attempt, suffix))
	err := c.doCaller(ctx, method, path, body, caller, out)
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		switch e.Code {
		case "secret_invalid", "secret_command_unavailable", "secret_busy", "secret_conflict", "secret_unavailable", "session_unavailable":
			return errors.New(e.Code)
		}
		switch e.Status {
		case 401, 403, 404:
			return errors.New("session_unavailable")
		}
	}
	return errSecretUncertain
}

// SecretSupport is advisory. Return only fixed guidance, never upstream diagnostics.
func (c *Client) SecretSupport(ctx context.Context, id int64, attempt int, caller *contract.SessionRef) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out struct {
		Available bool   `json:"available"`
		Code      string `json:"code"`
	}
	if err := c.secretCall(ctx, id, attempt, caller, "/support", nil, &out); err == nil {
		if out.Available && out.Code == "" {
			return true, ""
		}
		if !out.Available && out.Code == "secret_session_unavailable" {
			return false, "Check the harness connection and the active top-level task session. This adapter or session may not support proposals."
		}
		if !out.Available && out.Code == "secret_unavailable" {
			return false, "No trusted target for this run. Ask the operator to check the local consumer configuration and startup log."
		}
	}
	return false, "Support unconfirmed. Check the server version, current local launch and caller access."
}

func (c *Client) secretStatus(ctx context.Context, id int64, attempt int, caller *contract.SessionRef, suffix, ref string, body any) (SecretStatus, error) {
	var out SecretStatus
	if err := c.secretCall(ctx, id, attempt, caller, suffix, body, &out); err != nil {
		return SecretStatus{}, err
	}
	if !canonicalUUID(out.Ref) || ref != "" && out.Ref != ref || out.Expires.IsZero() {
		return SecretStatus{}, errSecretUncertain
	}
	switch out.State {
	case "pending_input", "ready", "pending_approval", "running", "denied", "expired", "succeeded", "failed", "unknown":
		return out, nil
	}
	return SecretStatus{}, errSecretUncertain
}

func (c *Client) RequestSecret(ctx context.Context, id int64, attempt int, caller *contract.SessionRef, in SecretRequest) (SecretStatus, error) {
	if !canonicalUUID(in.RequestID) {
		return SecretStatus{}, errSecretInvalid
	}
	return c.secretStatus(ctx, id, attempt, caller, "", "", in)
}

func (c *Client) RunWithSecret(ctx context.Context, id int64, attempt int, caller *contract.SessionRef, ref string, cmd SecretCommand) (SecretStatus, error) {
	if !canonicalUUID(ref) {
		return SecretStatus{}, errSecretInvalid
	}
	return c.secretStatus(ctx, id, attempt, caller, "/"+ref+"/propose", ref, map[string]SecretCommand{"command": cmd})
}

func (c *Client) GetSecretRequest(ctx context.Context, id int64, attempt int, caller *contract.SessionRef, ref string, wait int) (SecretStatus, error) {
	if !canonicalUUID(ref) || wait < 0 || wait > 25 {
		return SecretStatus{}, errSecretInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(wait+5)*time.Second)
	defer cancel()
	return c.secretStatus(ctx, id, attempt, caller, fmt.Sprintf("/%s?waitSeconds=%d", ref, wait), ref, nil)
}
