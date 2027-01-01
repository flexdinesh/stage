package consumer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	native "github.com/flexdinesh/stage/server/internal/machine/program"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/flexdinesh/stage/server/internal/testdir"
)

func TestConsumerPolicy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("requires unprivileged account")
	}
	dir := testdir.Short(t)
	program, err := os.ReadFile("/bin/cat")
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "consumer")
	if err := os.WriteFile(exe, program, 0700); err != nil {
		t.Fatal(err)
	}
	local := machine.NewLocal(db.LocalMachine, harness.Profile{Kind: harness.ProfileDesktop, LocalProcesses: true}, nil)
	p := native.Policy{Team: 2, Account: 3, Project: 4, Timeout: 5, SHA256: fmt.Sprintf("%x", sha256.Sum256(program)),
		Command: secretuse.Command{Executable: exe, Dir: dir, Args: []string{}}}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(b)
	if _, err := New(local, false, raw); err == nil {
		t.Fatal("shared pin accepted on personal server")
	}
	for _, profile := range []harness.Profile{{Kind: harness.ProfileContainer, LocalProcesses: true}, {Kind: harness.ProfileServer}} {
		if _, err := New(machine.NewLocal(db.LocalMachine, profile, nil), true, raw); err == nil {
			t.Fatal("unsupported machine profile")
		}
	}
	for _, bad := range []string{
		strings.Replace(raw, p.SHA256, strings.Repeat("a", 64), 1),
		strings.Replace(raw, "[]", "[null]", 1),
		strings.Replace(raw, "[]", "null", 1),
		strings.Replace(raw, `"accountId":3`, `"accountId":0`, 1),
		strings.Replace(raw, `"projectId":4`, `"projectId":4,"projectId":5`, 1),
		strings.Replace(raw, `"timeoutSeconds":5`, `"timeoutSeconds":61`, 1),
		strings.Replace(raw, `"timeoutSeconds":5`, `"shell":true`, 1),
	} {
		if _, err := New(local, true, bad); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	// Even a matching digest cannot authorize a script or an executable
	// for the other OS. A foreign binary might run via a host interpreter.
	foreign := string([]byte{0x7f, 'E', 'L', 'F'})
	if runtime.GOOS == "linux" {
		foreign = string([]byte{0xcf, 0xfa, 0xed, 0xfe})
	}
	for _, data := range []string{"#!/bin/sh", foreign} {
		if err := os.WriteFile(exe, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
		matching := strings.Replace(raw, p.SHA256, fmt.Sprintf("%x", sha256.Sum256([]byte(data))), 1)
		if _, err := New(local, true, matching); err == nil {
			t.Fatal("non-native program accepted")
		}
	}
	if err := os.WriteFile(exe, program, 0700); err != nil {
		t.Fatal(err)
	}
	resolve, err := New(local, true, raw)
	if err != nil {
		t.Fatal(err)
	}
	run := db.HostRun{SecretRun: db.SecretRun{ProjectID: 4, Owner: db.AttemptIdentity{TeamID: 2, InitiatorUserID: 3}}, MachineID: db.LocalMachine}
	target, ok := resolve(t.Context(), run)
	if !ok {
		t.Fatal("shared owner rejected")
	}
	for _, change := range []func(*db.HostRun){
		func(r *db.HostRun) { r.Personal = true },
		func(r *db.HostRun) { r.MachineID++ },
		func(r *db.HostRun) { r.Owner.TeamID++ },
		func(r *db.HostRun) { r.Owner.InitiatorUserID++ },
		func(r *db.HostRun) { r.ProjectID++ },
	} {
		other := run
		change(&other)
		if _, ok := resolve(t.Context(), other); ok {
			t.Fatal("scope mismatch accepted")
		}
	}
	// Replacing a program in place can preserve its inode, size and mtime.
	info, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	program[len(program)-1] ^= 1
	if err := os.WriteFile(exe, program, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(exe, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	in := bytes.NewBufferString("synthetic\n")
	if target.Run(t.Context(), in) != secretuse.Unknown || in.Len() == 0 {
		t.Fatal("changed executable consumed input")
	}
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if _, ok := resolve(t.Context(), run); ok {
		t.Fatal("writable directory accepted")
	}
}
