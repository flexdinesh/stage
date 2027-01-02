// Package agentfiles keeps the person's shared instructions in the files
// coding agents read on one machine (docs/adr/0052-shared-instructions.md).
//
// Every file is the person's until Stage can prove it wrote it. Stage moves
// what it finds aside before it writes, and turning the instructions off moves
// it back.
package agentfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agenthome"
)

// Statuses of a File.
const (
	// StatusCurrent: the file holds the shared instructions.
	StatusCurrent = "current"
	// StatusOwn: the person's own file, or a link. Stage leaves it alone.
	StatusOwn = "own"
	// StatusEdited: someone changed the file after Stage wrote it. Stage
	// leaves it alone.
	StatusEdited = "edited"
	// StatusRemoved: someone deleted the file after Stage wrote it.
	StatusRemoved = "removed"
	// StatusEmpty: there is no shared text yet, so Stage wrote nothing.
	StatusEmpty = "empty"
	// StatusFailed: Stage could not read or write it (Problem).
	StatusFailed = "failed"
	// StatusLeft: the instructions are off, and the file stayed because
	// someone changed it. Backup, when set, is the original beside it.
	StatusLeft = "left"
)

// Wanted is what a machine's instructions should be.
type Wanted struct {
	On bool `json:"on"`
	// Text is the whole file (Compose), "" while off or without a text.
	Text string `json:"text"`
}

// Digest identifies w. State echoes it, so the main server sends only what the
// machine does not have yet.
func (w Wanted) Digest() string {
	if !w.On {
		return "off"
	}
	return digest(w.Text)
}

// Compose is the file for the shared text and one machine's extra text.
func Compose(text, extra string) string {
	parts := []string{}
	for _, part := range []string{text, extra} {
		if part = trim(part); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// State is the shared instructions on one machine.
type State struct {
	// Wanted is the Digest of what this state answers.
	Wanted string `json:"wanted"`
	// Files has one entry per agent found while on. While off it has only
	// the files that stayed behind.
	Files []File `json:"files"`
}

// File is one agent's instructions file.
type File struct {
	// Agent is the harness kind of the agent that reads it.
	Agent string `json:"agent"`
	// Path, Backup, Aside and HiddenBy have the home directory as ~.
	Path   string `json:"path"`
	Status string `json:"status"`
	// Backup is where the person's original is while Stage's file is in its
	// place.
	Backup string `json:"backup,omitempty"`
	// Aside is where an own or edited file would move to make way for the
	// shared instructions.
	Aside string `json:"aside,omitempty"`
	// HiddenBy is a file the agent reads instead of this one.
	HiddenBy string             `json:"hiddenBy,omitempty"`
	Problem  *agenthome.Problem `json:"problem,omitempty"`
}

// Failed reports whether Stage could not bring a file up to date.
func (s *State) Failed() bool {
	for _, f := range s.Files {
		if f.Status == StatusFailed {
			return true
		}
	}
	return false
}

// MaxExisting is the most of an existing file Existing reads.
const MaxExisting = 64 << 10

// Existing is an instructions file as it is now, to start the shared text
// from.
type Existing struct {
	Agent string `json:"agent"`
	Path  string `json:"path"`
	// Text is "" when the file is TooLarge.
	Text     string `json:"text"`
	TooLarge bool   `json:"tooLarge"`
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// trim is text without the differences an editor makes at a line's or the
// file's end.
func trim(text string) string {
	return strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), " \t\n")
}
