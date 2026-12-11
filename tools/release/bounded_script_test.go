package main

// Tests of scripts/bounded.sh (docs/development.md#bounded-checks): the
// budget, the opt-out, nesting, the fallback without a systemd user manager,
// and the systemd slice through stub systemctl and systemd-run. Nothing
// touches the real user manager.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var boundedScript = filepath.Join("..", "..", "scripts", "bounded.sh")

// bounded runs scripts/bounded.sh with env on top of the environment minus
// the variables it sets (inherited under a bounded mise run) and returns
// combined output and exit code.
func bounded(t *testing.T, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{boundedScript}, args...)...)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "STAGE_CHECK_") || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMAXPROCS=") || strings.HasPrefix(kv, "PNPM_CONFIG_WORKSPACE_CONCURRENCY=") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

// noSystemd is a PATH whose systemctl and systemd-run fail first.
func noSystemd(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeStub(t, dir, "systemctl", "exit 1\n")
	writeStub(t, dir, "systemd-run", "exit 1\n")
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

func TestBoundedDefaultBudgetIsAQuarterOfCores(t *testing.T) {
	// Online cores, whatever cgroup quota or affinity this test runs under.
	b, err := exec.Command("getconf", "_NPROCESSORS_ONLN").Output()
	if err != nil {
		t.Skipf("getconf _NPROCESSORS_ONLN: %v", err)
	}
	cores, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	want := max(cores/4, 1)
	out, code := bounded(t, []string{"STAGE_CHECK_DRY_RUN=1"}, "echo", "hi")
	if code != 0 || !strings.Contains(out, fmt.Sprintf("jobs %d\n", want)) || !strings.Contains(out, "run echo hi\n") {
		t.Fatalf("exit %d, want jobs %d:\n%s", code, want, out)
	}
}

func TestBoundedOverrideAndValidation(t *testing.T) {
	out, code := bounded(t, []string{"STAGE_CHECK_DRY_RUN=1", "STAGE_CHECK_CPUS=5", noSystemd(t)}, "true")
	if code != 0 || out != "mode fallback\njobs 5\nrun true\n" {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, bad := range []string{"0", "abc", "-2", "1.5", "07"} {
		out, code := bounded(t, []string{"STAGE_CHECK_DRY_RUN=1", "STAGE_CHECK_CPUS=" + bad}, "true")
		if code != 2 || !strings.Contains(out, "STAGE_CHECK_CPUS must be a positive integer") {
			t.Fatalf("STAGE_CHECK_CPUS=%s: exit %d:\n%s", bad, code, out)
		}
	}
}

func TestBoundedUnboundedAndNestedRunAsIs(t *testing.T) {
	out, code := bounded(t, []string{"STAGE_CHECK_UNBOUNDED=1", "STAGE_CHECK_CPUS=2"}, "sh", "-c", `echo "[$GOMAXPROCS][$STAGE_CHECK_JOBS]"`)
	if code != 0 || out != "[][]\n" {
		t.Fatalf("unbounded: exit %d:\n%s", code, out)
	}
	out, code = bounded(t, []string{"STAGE_CHECK_JOBS=2", "GOMAXPROCS=2", "STAGE_CHECK_DRY_RUN=1"}, "true")
	if code != 0 || out != "mode nested\njobs 2\nrun true\n" {
		t.Fatalf("nested: exit %d:\n%s", code, out)
	}
	if out, code := bounded(t, nil); code != 2 || !strings.Contains(out, "usage:") {
		t.Fatalf("no command: exit %d:\n%s", code, out)
	}
}

func TestBoundedFallbackSetsPerRunCaps(t *testing.T) {
	out, code := bounded(t, []string{"STAGE_CHECK_CPUS=2", "GOFLAGS=-mod=mod", noSystemd(t)},
		"sh", "-c", `echo "$GOMAXPROCS|$GOFLAGS|$PNPM_CONFIG_WORKSPACE_CONCURRENCY|$STAGE_CHECK_JOBS"; exit 3`)
	if code != 3 || out != "2|-mod=mod -p=2|2|2\n" {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestBoundedSystemdUsesSharedSlice(t *testing.T) {
	controllers, err := os.ReadFile("/sys/fs/cgroup/cgroup.controllers")
	if err != nil || !slices.Contains(strings.Fields(string(controllers)), "cpu") {
		t.Skip("needs cgroup v2 with the cpu controller at /sys/fs/cgroup")
	}
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	// The stub manager's cgroup is the root (its controllers file has cpu).
	writeStub(t, dir, "systemctl", `case "$2" in
  show) echo / ;;
  *) echo "systemctl $*" >>"$STUB_LOG" ;;
esac
`)
	writeStub(t, dir, "systemd-run", `echo "systemd-run $*" >>"$STUB_LOG"
while [ "$1" != -- ]; do shift; done
shift
exec "$@"
`)
	env := []string{"STAGE_CHECK_CPUS=3", "STUB_LOG=" + log, "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}
	out, code := bounded(t, env, "sh", "-c", `echo "$GOMAXPROCS"`)
	if code != 0 || out != "3\n" {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"systemctl --user set-property --runtime stagechecks.slice CPUQuota=300% CPUWeight=20\n",
		"systemd-run --user --scope --quiet --collect --slice=stagechecks.slice -- nice -n 10 ",
	} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("log lacks %q:\n%s", want, got)
		}
	}
	out, code = bounded(t, append(env, "STAGE_CHECK_DRY_RUN=1"), "true")
	if code != 0 || out != "mode systemd stagechecks.slice CPUQuota=300% CPUWeight=20\njobs 3\nrun true\n" {
		t.Fatalf("dry run: exit %d:\n%s", code, out)
	}
}
