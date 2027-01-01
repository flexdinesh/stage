package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// The Stage skill of a machine's agents (docs/adr/0047-agent-skill.md,
// docs/api.md "Machines").

// skillWorkerOutdated is the skill status of a worker older than the skill:
// it manages none until it is updated.
const skillWorkerOutdated = "worker_outdated"

// skillTimeout bounds a worker.skill call: it writes two small files.
const skillTimeout = 20 * time.Second

// machineSkill is the skill on machine id: null while it is offline, and when
// its Stage was not installed by the installer.
func (s *server) machineSkill(id int64) *agentskill.State {
	if id == s.Engine.Connections.Machines().DefaultID() {
		return s.Skill.State()
	}
	ready, _ := s.Channels.Advertisement(id)
	switch {
	case ready == nil:
		return nil
	case !slices.Contains(ready.ChannelKinds, workerchan.KindWorkerSkill):
		return &agentskill.State{Status: skillWorkerOutdated, Places: []agentskill.Place{}}
	}
	return ready.Skill
}

// changeMachineSkill is POST /api/machines/{id}/skill {action}: install the
// skill for the machine's agents, in place of edited copies too, or remove it
// and keep it away. Returns {skill}.
func (s *server) changeMachineSkill(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var body workerchan.SkillRequest
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	if body.Action != agentskill.ActionInstall && body.Action != agentskill.ActionRemove {
		return db.Invalid("Send action install or remove.")
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	if id == s.Engine.Connections.Machines().DefaultID() {
		if s.Skill.State() == nil {
			return &db.ConflictError{Code: workerchan.CodeSkillUnmanaged, Msg: "This Stage was not installed by its installer, so it does not manage the skill."}
		}
		st, err := s.Skill.Do(body.Action)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, workerchan.SkillReply{Skill: st})
		return nil
	}
	raw, err := s.Channels.CallRequiringKind(r.Context(), id, workerchan.KindWorkerSkill, workerchan.KindWorkerSkill, body, skillTimeout)
	if err != nil {
		return writeWorkerCallError(w, err)
	}
	var reply workerchan.SkillReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, reply)
	return nil
}
