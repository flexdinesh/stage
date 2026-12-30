package opencode

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/flexdinesh/stage/server/internal/execution"
)

type launchRecord struct {
	Intent, Endpoint, Marker, Session, Message, Directory, Phase string
	Process                                                      serverInfo
	PromptAt                                                     int64
}

func (r *launchRecord) advance(ctx context.Context, save execution.SaveCheckpoint, phase string) error {
	r.Phase = phase
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	return save(ctx, execution.Checkpoint{Version: 1, Data: b})
}
func (a *Adapter) checkSession(ctx context.Context, s session, r launchRecord, in execution.Intent) error {
	if s.ID != r.Session || s.Metadata["stageAttempt"] != r.Marker || s.Location.Directory != r.Directory || s.ParentID != "" || s.Time.Archived != 0 || s.ProjectID == "" {
		return errors.New("OpenCode session does not match the reserved launch destination")
	}
	if s.ProjectID != in.Project {
		// The prompt cannot be sent until the next checkpoint is durable.
		// This covers a race after preflight and older attempts on replay.
		// Never release a possibly sent prompt, or a worktree with setup effects.
		if r.Phase == "session-requested" && !in.Config.Bool(optionWorktree) && r.Directory == in.Directory &&
			s.Time.Created > 0 && s.Time.Updated == s.Time.Created && s.Time.Busy == 0 && s.Time.Idle == 0 &&
			s.Outcome == "" && s.Fork == nil && a.emptySession(ctx, r.Session) {
			return &execution.Rejected{Reason: workspaceChanged}
		}
		return errors.New("OpenCode session belongs to a different project. Check the existing session before linking.")
	}
	return nil
}

// An untouched session must also have no queued or delivered input. A
// failed or incomplete read leaves the attempt unconfirmed.
func (a *Adapter) emptySession(ctx context.Context, id string) bool {
	for _, suffix := range []string{"/inbox", "/message?limit=1"} {
		var page envelope[[]json.RawMessage]
		if err := a.get(ctx, "/api/session/"+id+suffix, &page); err != nil || page.Data == nil || len(page.Data) != 0 {
			return false
		}
	}
	return true
}

// OpenCode accepts data URLs and returns the decoded file's MIME type and
// base64 data on both the inbox item and the delivered user message.
type promptFile struct {
	Name, Mime string
	Data       []byte
}

func matchesImages(files []promptFile, images []execution.Image) bool {
	if len(files) != len(images) {
		return false
	}
	// OpenCode can resize or transcode images (including PNG to JPEG).
	// The checkpoint pins the original bytes. Verify the marked admission
	// has an image for each input, with the original names in order.
	for i, file := range files {
		if file.Name != images[i].Name || !strings.HasPrefix(file.Mime, "image/") || len(file.Data) == 0 {
			return false
		}
	}
	return true
}

func (r launchRecord) matchesPrompt(v admitted, in execution.Intent) bool {
	return v.Type == "user" && v.ID == r.Message && v.SessionID == r.Session && v.Payload.Text == in.Prompt &&
		v.Payload.Metadata["stageAttempt"] == r.Marker && matchesImages(v.Payload.Files, in.Images)
}

func (a *Adapter) verifyPrompt(ctx context.Context, r *launchRecord, in execution.Intent) error {
	prefix := "/api/session/" + r.Session
	inbox, err := a.userInbox(ctx, r.Session)
	if err != nil {
		return err
	}
	for _, v := range inbox {
		if r.matchesPrompt(v, in) {
			r.PromptAt = v.Time.Created
			return nil
		}
	}
	var m envelope[struct {
		message
		Files []promptFile
	}]
	if e := a.get(ctx, prefix+"/message/"+r.Message, &m); e != nil {
		if missing(e) {
			return errors.New("Initial prompt is unconfirmed. Check the session in OpenCode before linking it.")
		}
		return e
	}
	if m.Data.ID != r.Message || m.Data.Type != "user" || m.Data.Metadata["stageAttempt"] != r.Marker ||
		m.Data.Text != in.Prompt || !matchesImages(m.Data.Files, in.Images) {
		return errors.New("OpenCode prompt identity or content differs from the saved launch")
	}
	r.PromptAt = m.Data.Time.Created
	return nil
}

func (a *Adapter) Launch(ctx context.Context, in execution.Intent, cp execution.Checkpoint, save execution.SaveCheckpoint) (execution.Observation, error) {
	var zero execution.Observation
	if in.RequestID == "" || in.ConnectionID != a.connection {
		return zero, errors.New("invalid OpenCode launch identity")
	}
	contract, err := a.checkContract(ctx)
	if err != nil {
		return zero, err
	}
	info := contract.info
	encoded, e := json.Marshal(in)
	if e != nil {
		return zero, e
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(encoded))
	var r launchRecord
	fresh := cp.Version == 0 && (len(cp.Data) == 0 || string(cp.Data) == "null")
	if fresh {
		b := make([]byte, 16)
		if _, e = rand.Read(b); e != nil {
			return zero, e
		}
		key := hex.EncodeToString(b)
		r = launchRecord{Intent: digest, Endpoint: a.endpoint, Process: info, Marker: key, Session: "ses_" + key, Message: "msg_" + key, Directory: in.Directory, Phase: "ready"}
	} else {
		if cp.Version != 1 || json.Unmarshal(cp.Data, &r) != nil || r.Phase == "ready" || r.Intent != digest || r.Endpoint != a.endpoint || r.Marker == "" || r.Session != "ses_"+r.Marker || r.Message != "msg_"+r.Marker || r.Directory == "" {
			return zero, errors.New("OpenCode launch checkpoint cannot be verified. Review the existing session.")
		}
	}
	if r.Phase == "worktree-requested" {
		return zero, errors.New("OpenCode worktree creation is unconfirmed. Verify setup in OpenCode and link an existing session.")
	}
	ref := execution.SessionRef{ConnectionID: a.connection, ExternalSessionID: r.Session}
	if fresh && in.Config.Bool(optionWorktree) {
		c, e := a.FeaturesForWorkspace(ctx, in.Project, in.Directory)
		if e != nil {
			return zero, e
		}
		if _, e = selection(c, in); e != nil {
			return zero, e
		}
		if e = r.advance(ctx, save, "worktree-requested"); e != nil {
			return zero, e
		}
		var tree location
		if e = a.request(ctx, "POST", "/api/worktree", map[string]string{"projectID": in.Project, "from": in.Directory, "name": "stage-" + r.Marker}, &tree); e != nil {
			return zero, e
		}
		if tree.Directory == "" || tree.Directory == in.Directory {
			return zero, errors.New("OpenCode returned an invalid new worktree directory")
		}
		r.Directory = tree.Directory
		if e = r.advance(ctx, save, "workspace-created"); e != nil {
			return zero, e
		}
	}
	if r.Phase == "ready" || r.Phase == "workspace-created" {
		if r.Phase == "workspace-created" {
			if !fresh && (info != r.Process || info.Hostname == "" || info.PID <= 0) {
				return zero, errors.New("OpenCode restarted before session creation. Verify the worktree and link the existing session.")
			}
			if e = a.verifyWorktree(ctx, in.Project, r.Directory); e != nil {
				return zero, e
			}
		}
		c, e := a.FeaturesForWorkspace(ctx, in.Project, r.Directory)
		if e != nil {
			return zero, e
		}
		model, e := selection(c, in)
		if e != nil {
			if r.Phase == "workspace-created" {
				return zero, fmt.Errorf("Worktree was created but launch configuration is unavailable: %s", e)
			}
			return zero, e
		}
		create := map[string]interface{}{"id": r.Session, "title": in.Title, "location": location{Directory: r.Directory}, "metadata": map[string]string{"stageAttempt": r.Marker}}
		if in.Config.Mode != "" {
			create["agent"] = in.Config.Mode
		}
		if model != nil {
			create["model"] = model
		}
		if e = r.advance(ctx, save, "session-requested"); e != nil {
			return zero, e
		}
		var result envelope[session]
		if e = a.request(ctx, "POST", "/api/session", create, &result); e != nil {
			return zero, e
		}
		if err := a.checkSession(ctx, result.Data, r, in); err != nil {
			return zero, err
		}
	}
	if r.Phase != "session-requested" && r.Phase != "prompt-requested" && r.Phase != "admitted" {
		return zero, errors.New("unknown OpenCode launch checkpoint phase")
	}
	s, e := a.readSession(ctx, ref)
	if errors.Is(e, execution.ErrNotFound) {
		return zero, errors.New("Reserved OpenCode session is unconfirmed. Restore the original service or link a verified session.")
	}
	if e != nil {
		return zero, e
	}
	if err := a.checkSession(ctx, s, r, in); err != nil {
		return zero, err
	}
	switch r.Phase {
	case "session-requested":
		prompt := map[string]interface{}{"id": r.Message, "text": in.Prompt, "metadata": map[string]string{"stageAttempt": r.Marker}}
		if len(in.Images) > 0 {
			if !contract.images {
				return zero, errors.New("OpenCode no longer accepts prompt images. Check the existing session.")
			}
			files := make([]map[string]string, len(in.Images))
			for i, img := range in.Images {
				files[i] = map[string]string{"name": img.Name, "uri": "data:" + img.MimeType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)}
			}
			prompt["files"] = files
		}
		if e = r.advance(ctx, save, "prompt-requested"); e != nil {
			return zero, e
		}
		var result envelope[admitted]
		if e = a.request(ctx, "POST", "/api/session/"+r.Session+"/prompt", prompt, &result); e != nil {
			return zero, e
		}
		if !r.matchesPrompt(result.Data, in) {
			return zero, errors.New("OpenCode returned a mismatched prompt admission")
		}
		r.PromptAt = result.Data.Time.Created
	case "prompt-requested":
		if e = a.verifyPrompt(ctx, &r, in); e != nil {
			return zero, e
		}
	}
	if r.PromptAt <= 0 {
		return zero, errors.New("OpenCode prompt has no admission timestamp")
	}
	if r.Phase != "admitted" {
		if e = r.advance(ctx, save, "admitted"); e != nil {
			return zero, e
		}
	}
	o, e := a.Observe(ctx, ref)
	if e != nil {
		return zero, e
	}
	if o.State == "idle" || o.EndedAt != nil && o.EndedAt.UnixMilli() < r.PromptAt {
		return zero, errors.New("Prompt admitted. Waiting for OpenCode to report execution.")
	}
	return o, nil
}
