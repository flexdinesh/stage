package worker

import (
	"context"
	"encoding/json"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// agentFilesHandler answers workerchan.KindWorkerAgentFiles; the new state
// also goes out in ready.
func agentFilesHandler(m *agentfiles.Manager) workerchan.WorkerHandler {
	return func(_ context.Context, env workerchan.Envelope, _ workerchan.Upcall) (any, error) {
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
		return workerchan.RefreshCapabilities{Value: out}, nil
	}
}

// agentFilesReader answers workerchan.KindWorkerAgentFilesRead.
func agentFilesReader(m *agentfiles.Manager) workerchan.WorkerHandler {
	return func(context.Context, workerchan.Envelope, workerchan.Upcall) (any, error) {
		return workerchan.AgentFilesFound{Instructions: m.Existing()}, nil
	}
}
