package store

import (
	"context"
	"time"
)

// Skill is a shared skill in a person's library, without its files.
type Skill struct {
	ID          int64
	Name        string
	Description string
	// Repository is owner/name on GitHub, Folder the skill's in it ("": the
	// repository's own), Branch the branch or tag updates come from, and
	// Commit the one its files are from.
	Repository string
	Folder     string
	Branch     string
	Commit     string
	// Hash identifies its files (skillpack.Manifest.Hash).
	Hash      string
	Files     int
	Size      int64
	UpdatedAt time.Time
	// Machines use it.
	Machines []SkillMachine
}

// SkillMachine is a machine that uses a skill.
type SkillMachine struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

// MachineSkills is what a machine uses of its owner's library.
type MachineSkills struct {
	MachineID   int64
	Label       string
	OwnerUserID int64
	// Skills are in the order of their names.
	Skills []MachineSkill
}

// MachineSkill is one skill on a machine. Added is higher each time it is
// added there.
type MachineSkill struct {
	ID    int64
	Name  string
	Hash  string
	Added int64
}

// SkillRows is the shared skills repository (ADR 0052). Only Pack and Part
// read a skill's bytes.
type SkillRows interface {
	// List is the user's library, by name.
	List(ctx context.Context, user int64) ([]Skill, error)
	// Insert adds s to the user's library; false when it has one of that name.
	Insert(ctx context.Context, user int64, s Skill, pack []byte) (bool, error)
	// Update replaces what the user's skill s.ID had at commit from; false
	// when it is at another.
	Update(ctx context.Context, user int64, s Skill, from string, pack []byte) (bool, error)
	// Delete removes it from the library and from every machine.
	Delete(ctx context.Context, user, id int64) (bool, error)
	// Pack is the skill's packed files (ErrNotFound).
	Pack(ctx context.Context, user, id int64) ([]byte, error)
	// Part is at most n bytes from offset of a skill machine uses, found by
	// its hash, and how many there are (ErrNotFound).
	Part(ctx context.Context, machine int64, hash string, offset, n int64) (data []byte, size int64, err error)
	// Machines lists the machines not removed (machine 0: all), by id. An
	// unmapped machine is user 1's.
	Machines(ctx context.Context, machine int64) ([]MachineSkills, error)
	// AddToMachine adds it, again when it is there.
	AddToMachine(ctx context.Context, machine, skill int64) error
	RemoveFromMachine(ctx context.Context, machine, skill int64) error
	// ForgetMachine removes every skill from a machine.
	ForgetMachine(ctx context.Context, machine int64) error
}
