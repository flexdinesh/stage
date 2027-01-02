package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Shared skills (ADR 0052): one library per person, used by the machines they
// own and added each skill to.

type (
	Skill         = store.Skill
	SkillMachine  = store.SkillMachine
	MachineSkills = store.MachineSkills
	MachineSkill  = store.MachineSkill
)

const (
	// CodeSkillExists: the library has a skill of that name.
	CodeSkillExists = "skill_exists"
	// CodeSkillChanged: the skill is no longer at the commit the change names.
	CodeSkillChanged = "skill_changed"
)

// NewSkill is a skill with its packed files.
type NewSkill struct {
	Skill
	Pack []byte
}

// ListSkills is the user's library, by name.
func (s *Store) ListSkills(ctx context.Context, user int64) ([]Skill, error) {
	return read(ctx, s, func(tx store.Tx) ([]Skill, error) { return tx.Skills().List(ctx, user) })
}

// GetSkill is one of the user's skills.
func (s *Store) GetSkill(ctx context.Context, user, id int64) (Skill, error) {
	return read(ctx, s, func(tx store.Tx) (Skill, error) { return getSkill(ctx, tx, user, id) })
}

func getSkill(ctx context.Context, tx store.Tx, user, id int64) (Skill, error) {
	all, err := tx.Skills().List(ctx, user)
	if err != nil {
		return Skill{}, err
	}
	for _, sk := range all {
		if sk.ID == id {
			return sk, nil
		}
	}
	return Skill{}, ErrNotFound
}

// AddSkills adds all of them to the user's library, or none.
func (s *Store) AddSkills(ctx context.Context, user int64, add []NewSkill) ([]Skill, error) {
	return write(ctx, s, func(tx store.Tx) ([]Skill, error) {
		for _, n := range add {
			ok, err := tx.Skills().Insert(ctx, user, n.Skill, n.Pack)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, &ConflictError{Code: CodeSkillExists, Msg: fmt.Sprintf("You already have a skill named %s. Delete it first to replace it.", n.Name)}
			}
		}
		return tx.Skills().List(ctx, user)
	})
}

// UpdateSkill replaces what the user's skill had at commit from.
func (s *Store) UpdateSkill(ctx context.Context, user int64, n NewSkill, from string) (Skill, error) {
	return write(ctx, s, func(tx store.Tx) (Skill, error) {
		if _, err := getSkill(ctx, tx, user, n.ID); err != nil {
			return Skill{}, err
		}
		ok, err := tx.Skills().Update(ctx, user, n.Skill, from, n.Pack)
		if err != nil {
			return Skill{}, err
		}
		if !ok {
			return Skill{}, &ConflictError{Code: CodeSkillChanged, Msg: "This skill changed since you reviewed the update. Check for updates and review it again."}
		}
		return getSkill(ctx, tx, user, n.ID)
	})
}

// DeleteSkill removes it from the user's library and from every machine, and
// returns what it was.
func (s *Store) DeleteSkill(ctx context.Context, user, id int64) (Skill, error) {
	return write(ctx, s, func(tx store.Tx) (Skill, error) {
		sk, err := getSkill(ctx, tx, user, id)
		if err != nil {
			return sk, err
		}
		_, err = tx.Skills().Delete(ctx, user, id)
		return sk, err
	})
}

// SkillPack is the packed files of one of the user's skills.
func (s *Store) SkillPack(ctx context.Context, user, id int64) ([]byte, error) {
	return read(ctx, s, func(tx store.Tx) ([]byte, error) { return tx.Skills().Pack(ctx, user, id) })
}

// SkillPart is at most n bytes from offset of the packed files with this hash,
// of a skill machine uses, and how many there are.
func (s *Store) SkillPart(ctx context.Context, machine int64, hash string, offset, n int64) (data []byte, size int64, err error) {
	if offset < 0 || n < 1 {
		return nil, 0, Invalid("offset: not in the skill")
	}
	data, err = read(ctx, s, func(tx store.Tx) ([]byte, error) {
		var data []byte
		data, size, err = tx.Skills().Part(ctx, machine, hash, offset, n)
		return data, err
	})
	return data, size, err
}

// ListMachineSkills lists every machine with the skills it uses.
func (s *Store) ListMachineSkills(ctx context.Context) ([]MachineSkills, error) {
	return read(ctx, s, func(tx store.Tx) ([]MachineSkills, error) { return tx.Skills().Machines(ctx, 0) })
}

// GetMachineSkills is one machine's (ErrNotFound when unknown or removed).
func (s *Store) GetMachineSkills(ctx context.Context, machine int64) (MachineSkills, error) {
	return read(ctx, s, func(tx store.Tx) (MachineSkills, error) { return machineSkills(ctx, tx, machine) })
}

func machineSkills(ctx context.Context, tx store.Tx, machine int64) (MachineSkills, error) {
	ms, err := tx.Skills().Machines(ctx, machine)
	if err != nil {
		return MachineSkills{}, err
	}
	if len(ms) != 1 {
		return MachineSkills{}, ErrNotFound
	}
	return ms[0], nil
}

// SetMachineSkill adds one of user's skills to their machine, again when it is
// there, or removes it. A machine of someone else is 403 resource_forbidden.
func (s *Store) SetMachineSkill(ctx context.Context, user, machine, skill int64, on bool) error {
	_, err := write(ctx, s, func(tx store.Tx) (struct{}, error) {
		none := struct{}{}
		if err := tx.Machines().Lock(ctx, machine); err != nil && !errors.Is(err, ErrNotFound) {
			return none, err
		}
		m, err := machineSkills(ctx, tx, machine)
		if err != nil {
			return none, err
		}
		if m.OwnerUserID != user {
			return none, NotMachineOwner()
		}
		if _, err := getSkill(ctx, tx, user, skill); err != nil {
			return none, err
		}
		if on {
			return none, tx.Skills().AddToMachine(ctx, machine, skill)
		}
		return none, tx.Skills().RemoveFromMachine(ctx, machine, skill)
	})
	return err
}
