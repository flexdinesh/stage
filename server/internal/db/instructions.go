package db

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Shared instructions (ADR 0052): one text per person for all their agents,
// used by the machines they own and turned it on for.

type (
	Instructions        = store.Instructions
	MachineInstructions = store.MachineInstructions
)

// MaxInstructions bounds the shared text and a machine's extra text, in UTF-8
// bytes.
const MaxInstructions = 64 << 10

// CodeInstructionsChanged: the save names a revision that is no longer the
// text's.
const CodeInstructionsChanged = "instructions_changed"

func instructionsText(field, v string) (string, error) {
	v = strings.TrimRight(strings.ReplaceAll(v, "\r\n", "\n"), " \t\n")
	if !utf8.ValidString(v) || strings.ContainsRune(v, 0) || len(v) > MaxInstructions {
		return "", Invalid("%s must be UTF-8 text, at most 64 KiB", field)
	}
	return v, nil
}

// GetInstructions is the user's shared text.
func (s *Store) GetInstructions(ctx context.Context, user int64) (Instructions, error) {
	return read(ctx, s, func(tx store.Tx) (Instructions, error) { return tx.Instructions().Get(ctx, user) })
}

// SaveInstructions replaces the user's shared text, read at revision (0: none
// yet). The same text counts no revision.
func (s *Store) SaveInstructions(ctx context.Context, user int64, text string, revision int64) (Instructions, error) {
	text, err := instructionsText("text", text)
	if err != nil {
		return Instructions{}, err
	}
	return write(ctx, s, func(tx store.Tx) (Instructions, error) {
		rows := tx.Instructions()
		cur, err := rows.Get(ctx, user)
		if err != nil {
			return Instructions{}, err
		}
		if cur.Revision == revision && cur.Text == text {
			return cur, nil
		}
		saved, err := rows.Save(ctx, user, text, revision)
		if err != nil {
			return Instructions{}, err
		}
		if !saved {
			return Instructions{}, &ConflictError{Code: CodeInstructionsChanged, Msg: "The shared instructions changed since you read them. Read them again, then make your change."}
		}
		return rows.Get(ctx, user)
	})
}

// ListMachineInstructions lists every machine's use of its owner's text.
func (s *Store) ListMachineInstructions(ctx context.Context) ([]MachineInstructions, error) {
	return read(ctx, s, func(tx store.Tx) ([]MachineInstructions, error) { return tx.Instructions().Machines(ctx, 0) })
}

// GetMachineInstructions is one machine's use (ErrNotFound when unknown or
// removed).
func (s *Store) GetMachineInstructions(ctx context.Context, machine int64) (MachineInstructions, error) {
	return read(ctx, s, func(tx store.Tx) (MachineInstructions, error) { return machineInstructions(ctx, tx, machine) })
}

func machineInstructions(ctx context.Context, tx store.Tx, machine int64) (MachineInstructions, error) {
	ms, err := tx.Instructions().Machines(ctx, machine)
	if err != nil {
		return MachineInstructions{}, err
	}
	if len(ms) != 1 {
		return MachineInstructions{}, ErrNotFound
	}
	return ms[0], nil
}

// MachineInstructionsPatch changes its Set fields.
type MachineInstructionsPatch struct {
	On    Optional[bool]   `json:"on"`
	Extra Optional[string] `json:"extra"`
}

// SetMachineInstructions changes how user's machine uses their text. A machine
// of someone else is 403 resource_forbidden.
func (s *Store) SetMachineInstructions(ctx context.Context, user, machine int64, p MachineInstructionsPatch) (MachineInstructions, error) {
	if !p.On.Set && !p.Extra.Set || p.On.Null || p.Extra.Null {
		return MachineInstructions{}, Invalid("Send on (true or false), extra (text), or both.")
	}
	extra, err := instructionsText("extra", p.Extra.V)
	if err != nil {
		return MachineInstructions{}, err
	}
	return write(ctx, s, func(tx store.Tx) (MachineInstructions, error) {
		if err := tx.Machines().Lock(ctx, machine); err != nil && !errors.Is(err, ErrNotFound) {
			return MachineInstructions{}, err
		}
		m, err := machineInstructions(ctx, tx, machine)
		if err != nil {
			return m, err
		}
		if m.OwnerUserID != user {
			return m, NotMachineOwner()
		}
		if p.On.Set {
			m.On = p.On.V
		}
		if p.Extra.Set {
			m.Extra = extra
		}
		return m, tx.Instructions().SetMachine(ctx, machine, m.On, m.Extra)
	})
}

// NotMachineOwner refuses a change only a machine's owner makes.
func NotMachineOwner() error {
	return &ForbiddenError{Code: "resource_forbidden", Msg: "Only this machine's owner can do this."}
}
