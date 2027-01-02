package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/skills"
)

// Shared skills (docs/adr/0052-shared-instructions.md, docs/api/skills.md): a
// person's own library from public GitHub repositories, and the machines they
// own that use each one. Agents neither read nor change any of it.

// skillView is a skill of the library.
type skillView struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Repository  string            `json:"repository"`
	Folder      string            `json:"folder"`
	Branch      string            `json:"branch"`
	Commit      string            `json:"commit"`
	Files       int               `json:"files"`
	Size        int64             `json:"size"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	Machines    []db.SkillMachine `json:"machines"`
}

func viewSkill(sk db.Skill) skillView {
	return skillView{ID: sk.ID, Name: sk.Name, Description: sk.Description, Repository: sk.Repository, Folder: sk.Folder,
		Branch: sk.Branch, Commit: sk.Commit, Files: sk.Files, Size: sk.Size, UpdatedAt: sk.UpdatedAt, Machines: sk.Machines}
}

func writeSkills(w http.ResponseWriter, status int, all []db.Skill) error {
	out := make([]skillView, len(all))
	for i, sk := range all {
		out[i] = viewSkill(sk)
	}
	writeJSON(w, status, map[string][]skillView{"skills": out})
	return nil
}

// listSkills is GET /api/skills.
func (s *server) listSkills(w http.ResponseWriter, r *http.Request, user int64) error {
	all, err := s.Store.ListSkills(r.Context(), user)
	if err != nil {
		return err
	}
	return writeSkills(w, http.StatusOK, all)
}

// findSkills is POST /api/skills/find {source, ref?, folder?}.
func (s *server) findSkills(w http.ResponseWriter, r *http.Request, _ int64) error {
	var body struct {
		Source string `json:"source"`
		Ref    string `json:"ref"`
		Folder string `json:"folder"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	found, err := s.Skills.Find(r.Context(), body.Source, body.Ref, body.Folder)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, found)
	return nil
}

// addSkills is POST /api/skills {repository, branch, commit, folders}.
func (s *server) addSkills(w http.ResponseWriter, r *http.Request, user int64) error {
	var body skills.Choice
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	all, err := s.Skills.Add(r.Context(), user, body)
	if err != nil {
		return err
	}
	return writeSkills(w, http.StatusCreated, all)
}

// checkSkills is POST /api/skills/check.
func (s *server) checkSkills(w http.ResponseWriter, r *http.Request, user int64) error {
	updates, err := s.Skills.Check(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string][]skills.Update{"updates": updates})
	return nil
}

// reviewSkill is GET /api/skills/{id}/changes?commit=.
func (s *server) reviewSkill(w http.ResponseWriter, r *http.Request, user int64) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	review, err := s.Skills.Review(r.Context(), user, id, r.URL.Query().Get("commit"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, review)
	return nil
}

// applySkill is POST /api/skills/{id}/apply {from, commit}.
func (s *server) applySkill(w http.ResponseWriter, r *http.Request, user int64) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var body struct {
		From   string `json:"from"`
		Commit string `json:"commit"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	sk, machines, err := s.Skills.Apply(r.Context(), user, id, body.From, body.Commit)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		Skill    skillView        `json:"skill"`
		Machines []skills.Machine `json:"machines"`
	}{viewSkill(sk), machines})
	return nil
}

// deleteSkill is DELETE /api/skills/{id}.
func (s *server) deleteSkill(w http.ResponseWriter, r *http.Request, user int64) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	machines, err := s.Skills.Delete(r.Context(), user, id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string][]skills.Machine{"machines": machines})
	return nil
}

// machineSkills is GET /api/machines/{id}/skills.
func (s *server) machineSkills(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	m, err := s.Skills.Machine(r.Context(), user, machine)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, m)
	return nil
}

// setMachineSkill is PUT and DELETE /api/machines/{id}/skills/{skill}.
func (s *server) setMachineSkill(on bool) func(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	return func(w http.ResponseWriter, r *http.Request, user, machine int64) error {
		skill, err := pathSkill(r)
		if err != nil {
			return err
		}
		m, err := s.Skills.SetMachine(r.Context(), user, machine, skill, on)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, m)
		return nil
	}
}

// useSkill is POST /api/machines/{id}/skills/{skill}/use {agent}.
func (s *server) useSkill(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	skill, err := pathSkill(r)
	if err != nil {
		return err
	}
	var body struct {
		Agent string `json:"agent"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	m, err := s.Skills.Use(r.Context(), user, machine, skill, body.Agent)
	if err != nil {
		return writeWorkerCallError(w, err)
	}
	writeJSON(w, http.StatusOK, m)
	return nil
}

func pathSkill(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("skill"), 10, 64)
	if err != nil || id < 1 {
		return 0, db.Invalid("Choose one of your shared skills.")
	}
	return id, nil
}
