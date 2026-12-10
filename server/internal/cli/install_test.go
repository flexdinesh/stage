package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/service"
)

func TestInstallUsage(t *testing.T) {
	if code, _, errOut := runService(t, &noManager{}, "install"); code != 2 || !strings.Contains(errOut, "--from DIR is required") {
		t.Fatalf("no --from: %d %q", code, errOut)
	}
	if code, _, _ := runService(t, &noManager{}, "install", "--from", "x", "--headless", "--desktop"); code != 2 {
		t.Fatalf("both modes: %d", code)
	}
	// --no-service is a known flag: the install gets as far as verifying.
	if code, _, _ := runService(t, &noManager{}, "install", "--from", t.TempDir(), "--headless", "--no-service"); code != install.CodeVerify {
		t.Fatalf("--no-service: %d", code)
	}
	if code, _, _ := runService(t, &noManager{}, "update", "extra"); code != 2 {
		t.Fatalf("update arg: %d", code)
	}
}

// A binary the installer did not install does not update or uninstall.
func TestUpdateRefusesUninstalledBinary(t *testing.T) {
	code, out, _ := runService(t, &noManager{}, "update", "--json")
	var r install.Result
	if code != install.CodeUnsupported || json.Unmarshal([]byte(out), &r) != nil || r.OK || !strings.Contains(r.Message, "not installed by the Stage installer") || r.Fix == "" {
		t.Fatalf("update: %d %s", code, out)
	}
	code, _, errOut := runService(t, &noManager{}, "uninstall")
	if code != install.CodeUnsupported || !strings.Contains(errOut, "no Stage installed by the installer") {
		t.Fatalf("uninstall: %d %s", code, errOut)
	}
}

type latestRelease string

func (v latestRelease) Latest(context.Context) (string, error) { return string(v), nil }

func (latestRelease) Fetch(context.Context, string, string, string, int64) error {
	return errors.New("unexpected release download")
}

func TestUpdateWithoutNewRelease(t *testing.T) {
	home := t.TempDir()
	platform := install.Platform{GOOS: "linux", Home: home}
	layout, err := install.LayoutFor(platform, "stage", install.ModeDesktop, "stage-local")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(layout.CLI), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.CLI, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := install.Record{Schema: 1, Identity: "stage", Mode: layout.Mode, Version: "1.2.3", CLI: layout.CLI, CLIName: "stage-local"}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(layout.Record, data, 0o600); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		switch key {
		case "HOME":
			return home
		case "XDG_RUNTIME_DIR":
			return home
		}
		return ""
	}
	var out, errOut bytes.Buffer
	env := cli.Env{
		Home: home, Executable: rec.CLI, Getenv: getenv, Stdout: &out, Stderr: &errOut,
		Releases: latestRelease(rec.Version),
		Service: func() service.Deps {
			return service.Deps{GOOS: "linux", UID: 1000, Getenv: getenv, Runner: &noManager{}, Self: func() string { return rec.CLI }}
		},
	}
	run := func(wantCode int, flags ...string) string {
		t.Helper()
		out.Reset()
		errOut.Reset()
		if code := cli.Run(t.Context(), append([]string{"update"}, flags...), env); code != wantCode {
			t.Fatalf("update %v exited %d, want %d: %s %s", flags, code, wantCode, &out, &errOut)
		}
		return out.String()
	}

	const status = "Stage 1.2.3 is up to date (desktop mode)"
	const reminder = "Make sure your agents on this machine are set up"
	s := run(0)
	if i, j := strings.Index(s, status), strings.Index(s, reminder); i < 0 || j <= i || strings.Count(s, reminder) != 1 {
		t.Fatalf("want version status followed by one agent setup reminder:\n%s", s)
	}
	for _, want := range []string{agenttools.SkillCommand, agenttools.SkillUpdateCommand, "Run stage-local setup", "~/.claude/CLAUDE.md", "~/.codex/AGENTS.md", "stage-local setup --mcp"} {
		if !strings.Contains(s, want) {
			t.Errorf("update output missing %q:\n%s", want, s)
		}
	}
	env.Releases = latestRelease("1.2.2")
	if s := run(0); !strings.Contains(s, "Stage 1.2.3 is newer than the latest stable release (1.2.2)") || !strings.Contains(s, reminder) {
		t.Errorf("want newer-version status and agent setup reminder:\n%s", s)
	}
	env.Releases = latestRelease(rec.Version)
	if s := run(0, "--check"); !strings.Contains(s, "Up to date") || strings.Contains(s, reminder) {
		t.Errorf("want version check output without a reminder:\n%s", s)
	}
	var result install.Result
	if s := run(0, "--json"); json.Unmarshal([]byte(s), &result) != nil || !result.OK || result.Changed || result.Message != status || result.Previous != "" {
		t.Errorf("want JSON version status:\n%s", s)
	}
	if s := run(install.CodeUsage, "--version", "bad"); strings.Contains(s+errOut.String(), reminder) || !strings.Contains(errOut.String(), "invalid version") {
		t.Errorf("want update error without a reminder:\n%s%s", s, &errOut)
	}
}

func TestInstallBadDirFailsVerification(t *testing.T) {
	code, out, _ := runService(t, &noManager{}, "install", "--from", t.TempDir(), "--headless", "--json")
	var r install.Result
	if code != install.CodeVerify || json.Unmarshal([]byte(out), &r) != nil || !strings.Contains(r.Message, "invalid release") {
		t.Fatalf("install: %d %s", code, out)
	}
}
