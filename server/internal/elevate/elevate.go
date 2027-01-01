// Package elevate runs one approved command at a time in a pseudo-terminal
// on this machine, as root through sudo or as the user Stage runs as, and
// lets a person answer what it asks (ADR 0048). It decides nothing: the
// server only sends what a person approved. Passwords and hidden replies
// arrive sealed to a key made for the run, go to the terminal and are
// removed from everything the command prints.
package elevate

import (
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/rand"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/harness"
)

// Worker channel kinds (docs/runtime.md "Elevated commands").
const (
	KindSupport = "elevated.support"
	KindOpen    = "elevated.open"
	KindSend    = "elevated.send"
	KindStop    = "elevated.stop"
	KindStatus  = "elevated.status"
)

// Host is a machine that runs elevated commands: this one (Runner) or a
// worker reached over its channel.
type Host interface {
	Support(ctx context.Context) (Support, error)
	// Open prepares a run and returns the key its input is sealed to.
	// Nothing runs until the first Send.
	Open(ctx context.Context, c Command) (Opened, error)
	// Send starts an opened run, or answers a running one.
	Send(ctx context.Context, in Input) error
	Stop(ctx context.Context, id string) error
	Status(ctx context.Context, q Query) (Status, error)
}

// ForProfile is the Runner of the machine this process runs on.
func ForProfile(p harness.Profile, path func() string) *Runner {
	r := &Runner{PATH: path}
	if p.Kind == harness.ProfileContainer {
		r.Unavailable = "Stage runs in a container here, so it can't run commands on this machine."
	}
	return r
}

// Support says what the machine can run.
type Support struct {
	Available bool `json:"available"`
	// Root: sudo is installed.
	Root   bool   `json:"root"`
	Reason string `json:"reason,omitempty"`
	User   string `json:"user"`
	Home   string `json:"home"`
}

// Command is what a person approved, exactly.
type Command struct {
	ID   string   `json:"id"`
	Argv []string `json:"argv"`
	Root bool     `json:"root"`
	Dir  string   `json:"dir"`
}

// Limits of one command (the API checks them first).
const (
	MaxArgs    = 256
	MaxCommand = 16 << 10
	MaxInput   = 4096
)

// Validate refuses what cannot be shown and run exactly.
func (c Command) Validate() error {
	size := 0
	for _, a := range c.Argv {
		if !utf8.ValidString(a) || strings.ContainsRune(a, 0) {
			return errors.New("a command must be text without NUL bytes")
		}
		size += len(a)
	}
	switch {
	case len(c.Argv) == 0 || strings.TrimSpace(c.Argv[0]) == "":
		return errors.New("a command is required")
	case strings.HasPrefix(c.Argv[0], "-"):
		return errors.New("a command cannot start with an option")
	case len(c.Argv) > MaxArgs || size > MaxCommand:
		return errors.New("the command is too long")
	case !filepath.IsAbs(c.Dir) || filepath.Clean(c.Dir) != c.Dir:
		return errors.New("the folder must be an absolute path")
	}
	return nil
}

// Opened is a prepared run.
type Opened struct {
	Key []byte `json:"key"`
}

// Input is one sealed line. Seq starts at 0 (the start of the run) and
// grows by one; a repeated or skipped number is refused.
type Input struct {
	ID     string `json:"id"`
	Seq    int    `json:"seq"`
	Hidden bool   `json:"hidden"`
	Sealed []byte `json:"sealed"`
}

// Query asks for what a run printed after Cursor. WaitMS holds the answer
// until something changes past Revision.
type Query struct {
	ID       string `json:"id"`
	Cursor   int64  `json:"cursor"`
	Revision int64  `json:"revision"`
	WaitMS   int    `json:"waitMs"`
}

// State is where a run stands on its machine.
type State string

const (
	Opening  State = "opening"
	Running  State = "running"
	Asking   State = "asking"   // it waits for a reply
	Screen   State = "screen"   // it opened a full-screen menu
	Ended    State = "ended"    // ExitCode is set
	Rejected State = "rejected" // sudo refused the password: nothing ran
	Stopped  State = "stopped"
	Unknown  State = "unknown" // no such run, or it did not end when stopped
)

// Done: the state no longer changes.
func (s State) Done() bool {
	return s == Ended || s == Rejected || s == Stopped || s == Unknown
}

// Prompt is the question a command waits on.
type Prompt struct {
	Text    string `json:"text"`
	Hidden  bool   `json:"hidden"`
	Confirm bool   `json:"confirm"`
}

// Status is a run's state and what it printed since Query.Cursor.
type Status struct {
	State    State   `json:"state"`
	Revision int64   `json:"revision"`
	Prompt   *Prompt `json:"prompt,omitempty"`
	ExitCode *int    `json:"exitCode,omitempty"`
	// Overtime: Stage stopped it at the time limit.
	Overtime bool `json:"overtime,omitempty"`
	// Key and Seq are what the next Input is sealed to and its number.
	Key []byte `json:"key,omitempty"`
	Seq int    `json:"seq"`
	// Output continues at Cursor; From is where it starts (later than asked
	// when older output was dropped). Line is the unfinished last line.
	From   int64  `json:"from"`
	Output string `json:"output"`
	Cursor int64  `json:"cursor"`
	Line   string `json:"line"`
}

func info(id string, seq int, hidden bool) []byte {
	return []byte("stage/elevated/1\x00" + id + "\x00" + strconv.Itoa(seq) + "\x00" + strconv.FormatBool(hidden))
}

// Seal encrypts line for the run's machine.
func Seal(key []byte, id string, seq int, hidden bool, line []byte) (Input, error) {
	pub, err := ecdh.X25519().NewPublicKey(key)
	if err != nil {
		return Input{}, err
	}
	pk, err := hpke.NewDHKEMPublicKey(pub)
	if err != nil {
		return Input{}, err
	}
	sealed, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.AES256GCM(), info(id, seq, hidden), line)
	return Input{ID: id, Seq: seq, Hidden: hidden, Sealed: sealed}, err
}

func newKey() (hpke.PrivateKey, []byte, error) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	priv, err := hpke.NewDHKEMPrivateKey(k)
	return priv, k.PublicKey().Bytes(), err
}

func open(key hpke.PrivateKey, in Input) ([]byte, error) {
	line, err := hpke.Open(key, hpke.HKDFSHA256(), hpke.AES256GCM(), info(in.ID, in.Seq, in.Hidden), in.Sealed)
	if err != nil {
		return nil, errors.New("the input could not be opened")
	}
	if !ValidInput(line) {
		clear(line)
		return nil, errors.New("the input must be one line")
	}
	return line, nil
}

// ValidInput: one line a terminal takes as typed. Control characters would
// act as keys.
func ValidInput(line []byte) bool {
	return len(line) <= MaxInput && utf8.Valid(line) && !slices.ContainsFunc(line, func(b byte) bool { return b < 0x20 && b != '\t' || b == 0x7f })
}
