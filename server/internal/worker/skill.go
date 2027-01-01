package worker

import (
	"context"
	"encoding/json"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// skillHandler answers workerchan.KindWorkerSkill; the new state also goes out
// in ready.
func skillHandler(m *agentskill.Manager) workerchan.WorkerHandler {
	return func(_ context.Context, env workerchan.Envelope, _ workerchan.Upcall) (any, error) {
		var req workerchan.SkillRequest
		if err := json.Unmarshal(env.Body, &req); err != nil {
			return nil, err
		}
		if m.Managed != nil && !m.Managed() {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeSkillUnmanaged, Message: "This worker was not installed by the Stage installer, so it does not manage the skill."}
		}
		st, err := m.Do(req.Action)
		if err != nil {
			return nil, err
		}
		return workerchan.RefreshCapabilities{Value: workerchan.SkillReply{Skill: st}}, nil
	}
}
