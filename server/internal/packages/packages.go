// Package packages is what a person can install on a machine from its page:
// each package's steps as the vendor's own commands, and a check that reads
// what state the package is in there (ADR 0051). It runs no step. The command
// runner does, for a person.
package packages

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/flexdinesh/stage/server/internal/toolpath"
)

// Package is one package a machine offers. In its commands {bin} stands for
// the binary found on the machine, by its full path.
type Package struct {
	ID, Name string
	// Maker is who publishes it.
	Maker string
	// Kind is the harness it brings ("": none).
	Kind string
	// Note is one line to read before installing.
	Note string
	// Bin is the name of its binary.
	Bin string
	// Find looks for the binary where look alone does not (nil: Bin on PATH).
	// It returns "" when there is none.
	Find func(look func(string) (string, error)) string
	// Install is the vendor's installer.
	Install string
	// Installed is where Install puts the binary, relative to the user's home.
	// Installing again updates that copy only, so Stage offers it for no other.
	Installed string
	// Update is the command that updates the binary at bin, "" when Stage
	// knows none (nil: Install, for the copy at Installed).
	Update func(bin string, tools toolpath.Tools) string
	// Start is the step that starts its service (nil: it has none).
	Start *Start
	// SignIn is the step that signs a person in (nil: not from Stage).
	SignIn *SignIn
}

// Start starts a package's service.
type Start struct {
	Command string
	// Running reports whether the service runs now.
	Running func(context.Context, CLI) (bool, error)
}

// How a sign-in goes.
const (
	// Device: the person enters a code the command prints on a site.
	Device = "device"
	// Paste: the person pastes a code from a site into the command.
	Paste = "paste"
)

// SignIn signs a person in.
type SignIn struct {
	Command string
	// How is Device or Paste.
	How string
	// Host is the site the person signs in on.
	Host string
	// Code is a regular expression for the code the command prints (Device).
	Code string
	// SignedIn reports whether someone is signed in. It never returns or logs
	// a credential.
	SignedIn func(context.Context, CLI) (bool, error)
}

// State is where a package stands on a machine. It names the next step.
type State string

const (
	Missing   State = "missing"    // install
	Stopped   State = "stopped"    // start
	SignedOut State = "signed_out" // sign in
	Ready     State = "ready"      // none
	Unknown   State = "unknown"    // found, but the check failed: see Problem
)

// Status is one package as a machine reports it.
type Status struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Maker string `json:"maker"`
	Kind  string `json:"kind"`
	Note  string `json:"note"`
	State State  `json:"state"`
	// Problem is why State is Unknown.
	Problem string `json:"problem"`
	// Path and Version are of the binary found ("": none, or not read).
	Path    string `json:"path"`
	Version string `json:"version"`
	Steps   Steps  `json:"steps"`
}

// Steps are the steps a package has on this machine (nil: it has none).
type Steps struct {
	Install Step        `json:"install"`
	Update  *Step       `json:"update"`
	Start   *Step       `json:"start"`
	SignIn  *SignInStep `json:"signIn"`
}

// Step is the command line that runs a step, as the machine's user. It is ""
// while the package is missing, since it names the binary.
type Step struct {
	Command string `json:"command"`
}

// SignInStep is Step for a sign-in.
type SignInStep struct {
	Command string `json:"command"`
	How     string `json:"how"`
	Host    string `json:"host"`
	Code    string `json:"code"`
}

// status is p with its steps for the binary at path ("": missing).
func (p Package) status(path string, tools toolpath.Tools) Status {
	line := func(command string) string {
		if path == "" {
			return ""
		}
		return strings.ReplaceAll(command, "{bin}", Quote(path))
	}
	s := Status{ID: p.ID, Name: p.Name, Maker: p.Maker, Kind: p.Kind, Note: p.Note, State: Missing, Path: path, Steps: Steps{Install: Step{p.Install}}}
	if path != "" {
		update := ""
		if p.Update != nil {
			update = p.Update(path, tools)
		} else if home, err := os.UserHomeDir(); err == nil && path == filepath.Join(home, p.Installed) {
			update = p.Install
		}
		if update != "" {
			s.Steps.Update = &Step{update}
		}
	}
	if p.Start != nil {
		s.Steps.Start = &Step{line(p.Start.Command)}
	}
	if in := p.SignIn; in != nil {
		s.Steps.SignIn = &SignInStep{Command: line(in.Command), How: in.How, Host: in.Host, Code: in.Code}
	}
	return s
}

var plain = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

// Quote quotes s for a POSIX shell unless it is plainly safe.
func Quote(s string) string {
	if plain.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
