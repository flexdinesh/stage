package api

import (
	"net/http"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/instructions"
)

// Shared instructions (docs/adr/0052-shared-instructions.md,
// docs/api/instructions.md): a person's own text, and the machines they own
// that use it. Agents neither read nor change any of it.

// forPerson wraps a route of the signed-in person's instructions or skills.
func (s *server) forPerson(fn func(w http.ResponseWriter, r *http.Request, user int64) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if !personOnly(w, r, "Only the user reads and changes their shared instructions and skills, in Stage.") {
			return nil
		}
		user := db.ActingUser(r.Context())
		if s.Access != nil {
			user = accountActor(r.Context()).UserID
		}
		return fn(w, r, user)
	}
}

// forMachine is forPerson for the machine the path names.
func (s *server) forMachine(fn func(w http.ResponseWriter, r *http.Request, user, machine int64) error) func(http.ResponseWriter, *http.Request) error {
	return s.forPerson(func(w http.ResponseWriter, r *http.Request, user int64) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		return fn(w, r, user, id)
	})
}

// instructionsView is a person's shared text. Machines are the ones that use
// it, and after a save whether it reached them.
type instructionsView struct {
	Text      string                 `json:"text"`
	Revision  int64                  `json:"revision"`
	UpdatedAt *time.Time             `json:"updatedAt"`
	Machines  []instructions.Machine `json:"machines"`
}

func viewInstructions(in db.Instructions, machines []instructions.Machine) instructionsView {
	return instructionsView{Text: in.Text, Revision: in.Revision, UpdatedAt: in.UpdatedAt, Machines: machines}
}

// getInstructions is GET /api/instructions.
func (s *server) getInstructions(w http.ResponseWriter, r *http.Request, user int64) error {
	in, err := s.Store.GetInstructions(r.Context(), user)
	if err != nil {
		return err
	}
	machines, err := s.Instructions.Using(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, viewInstructions(in, machines))
	return nil
}

// saveInstructions is PUT /api/instructions {text, revision}.
func (s *server) saveInstructions(w http.ResponseWriter, r *http.Request, user int64) error {
	var body struct {
		Text     *string `json:"text"`
		Revision *int64  `json:"revision"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	if body.Text == nil || body.Revision == nil || *body.Revision < 0 {
		return db.Invalid("Send text and the revision you read (0: none yet).")
	}
	in, machines, err := s.Instructions.Save(r.Context(), user, *body.Text, *body.Revision)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, viewInstructions(in, machines))
	return nil
}

// machineInstructions is GET /api/machines/{id}/instructions.
func (s *server) machineInstructions(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	m, err := s.Instructions.Machine(r.Context(), user, machine)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, m)
	return nil
}

// setMachineInstructions is PATCH /api/machines/{id}/instructions {on, extra}.
func (s *server) setMachineInstructions(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	var p db.MachineInstructionsPatch
	if err := decodeStrict(r, &p); err != nil {
		return err
	}
	m, err := s.Instructions.SetMachine(r.Context(), user, machine, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, m)
	return nil
}

// useInstructions is POST /api/machines/{id}/instructions/use {agent}.
func (s *server) useInstructions(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	var body struct {
		Agent string `json:"agent"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	m, err := s.Instructions.Use(r.Context(), user, machine, body.Agent)
	if err != nil {
		return writeWorkerCallError(w, err)
	}
	writeJSON(w, http.StatusOK, m)
	return nil
}

// instructionsFiles is GET /api/machines/{id}/instructions/files.
func (s *server) instructionsFiles(w http.ResponseWriter, r *http.Request, user, machine int64) error {
	files, err := s.Instructions.Files(r.Context(), user, machine)
	if err != nil {
		return writeWorkerCallError(w, err)
	}
	writeJSON(w, http.StatusOK, struct {
		Files []agentfiles.Existing `json:"files"`
	}{files})
	return nil
}
