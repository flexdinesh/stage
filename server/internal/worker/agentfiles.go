package worker

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/skillpack"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// agentFilesHandler answers workerchan.KindWorkerAgentFiles; the new state
// also goes out in ready.
func agentFilesHandler(m *agentfiles.Manager) workerchan.WorkerHandler {
	return func(ctx context.Context, env workerchan.Envelope, up workerchan.Upcall) (any, error) {
		var req workerchan.AgentFilesRequest
		if err := json.Unmarshal(env.Body, &req); err != nil {
			return nil, err
		}
		var out workerchan.AgentFiles
		if in := req.Instructions; in != nil && in.Use != "" {
			st, err := m.Use(in.Wanted, in.Use)
			if err != nil {
				return nil, &workerchan.RemoteError{Code: workerchan.CodeAgentNotFound, Message: err.Error()}
			}
			out.Instructions = st
		} else if in != nil {
			out.Instructions = m.Apply(in.Wanted)
		}
		if in := req.Skills; in != nil && m.Skills != nil {
			use := agentfiles.UseSkill{}
			if in.Use != nil {
				use = *in.Use
			}
			st, err := m.Skills.Apply(ctx, in.Skills, use, skillFiles(up))
			if err != nil {
				return nil, &workerchan.RemoteError{Code: workerchan.CodeAgentNotFound, Message: err.Error()}
			}
			out.Skills = st
		}
		return workerchan.RefreshCapabilities{Value: out}, nil
	}
}

// agentFilesReader answers workerchan.KindWorkerAgentFilesRead.
func agentFilesReader(m *agentfiles.Manager) workerchan.WorkerHandler {
	return func(context.Context, workerchan.Envelope, workerchan.Upcall) (any, error) {
		return workerchan.AgentFilesFound{Instructions: m.Existing()}, nil
	}
}

// maxPack is above the largest skill skillpack packs.
const maxPack = 2 * skillpack.MaxBytes

// skillFiles gets a skill's packed files from the main server, a part at a
// time.
func skillFiles(up workerchan.Upcall) agentfiles.FetchSkill {
	return func(ctx context.Context, hash string) ([]byte, error) {
		var pack []byte
		for {
			raw, err := up(ctx, workerchan.KindAgentSkill, workerchan.SkillPartRequest{Hash: hash, Offset: int64(len(pack))})
			if err != nil {
				return nil, err
			}
			var part workerchan.SkillPart
			if err := json.Unmarshal(raw, &part); err != nil {
				return nil, err
			}
			pack = append(pack, part.Data...)
			switch {
			case int64(len(pack)) == part.Size:
				return pack, nil
			case len(part.Data) == 0, int64(len(pack)) > part.Size, part.Size > maxPack:
				return nil, errors.New("the main server sent something else")
			}
		}
	}
}
