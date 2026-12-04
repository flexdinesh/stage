//go:build unix

package toolpath

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeTool(t *testing.T, path, contents string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallerFallback(t *testing.T) {
	for _, dir := range []string{".local/share/pnpm", ".local/share/pnpm/bin", "Library/pnpm", "Library/pnpm/bin", ".local/share/mise/shims"} {
		t.Run(dir, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("PATH", t.TempDir())
			want := writeTool(t, filepath.Join(os.Getenv("HOME"), dir, "stage-test-tool"), "")
			r := &Resolver{Probe: func(context.Context) (string, error) {
				return "", errors.New("shell unavailable")
			}}
			path, err := r.LookPath("stage-test-tool")
			if err != nil || path != want {
				t.Fatalf("LookPath = %q, %v; want %q", path, err, want)
			}
		})
	}
}

func TestLookPathPrecedence(t *testing.T) {
	process, shell, home := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("PATH", process)
	t.Setenv("HOME", home)
	calls := 0
	r := &Resolver{Probe: func(context.Context) (string, error) {
		calls++
		return shell, nil
	}}
	dirs := []string{process, shell, filepath.Join(home, ".local/bin")}
	for _, dir := range dirs {
		writeTool(t, filepath.Join(dir, "stage-test-tool"), "")
	}
	for _, dir := range dirs {
		want := filepath.Join(dir, "stage-test-tool")
		got, err := r.LookPath("stage-test-tool")
		if err != nil || got != want {
			t.Fatalf("LookPath = %q, %v; want %q", got, err, want)
		}
		if err := os.Remove(want); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.LookPath("stage-test-tool"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("after removal, LookPath error = %v", err)
	}
	if calls != 1 {
		t.Fatalf("lookup probed shell %d times", calls)
	}
}

func TestRefresh(t *testing.T) {
	t.Setenv("PATH", "")
	t.Setenv("HOME", t.TempDir())
	calls := 0
	r := &Resolver{Probe: func(ctx context.Context) (string, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("probe has no deadline")
		}
		calls++
		if calls == 2 {
			return "/partial", errors.New("temporary failure")
		}
		if calls == 3 {
			return "/new", nil
		}
		return "/old", nil
	}}
	for _, tc := range []struct {
		expire bool
		calls  int
		first  string
	}{
		{false, 1, "/old"}, {false, 1, "/old"},
		{true, 2, "/old"}, {false, 2, "/old"},
		{true, 3, "/new"},
	} {
		if tc.expire {
			r.at = time.Now().Add(-MinRefresh)
		}
		r.Refresh()
		if first := filepath.SplitList(r.PATH())[0]; first != tc.first || calls != tc.calls {
			t.Fatalf("first PATH entry = %q after %d probes, want %q after %d", first, calls, tc.first, tc.calls)
		}
	}
}

func TestConcurrentFirstUseAndRefresh(t *testing.T) {
	shell := t.TempDir()
	var calls atomic.Int32
	release := make(chan struct{})
	r := &Resolver{Probe: func(context.Context) (string, error) {
		calls.Add(1)
		<-release
		return shell, nil
	}}
	const readers = 20
	var ready, finished sync.WaitGroup
	ready.Add(readers)
	for i := range readers {
		finished.Go(func() {
			ready.Done()
			if i%2 == 0 {
				r.Refresh()
			}
			if !slices.Contains(filepath.SplitList(r.PATH()), shell) {
				t.Error("concurrent reader missed login PATH")
			}
		})
	}
	ready.Wait()
	close(release)
	finished.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("concurrent first use ran %d probes", got)
	}
}

func TestExplicitPath(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	r := &Resolver{Home: home, Probe: func(context.Context) (string, error) {
		t.Fatal("explicit path invoked shell")
		return "", nil
	}}
	want := writeTool(t, filepath.Join(home, "my tools", "example"), "")
	for _, name := range []string{want, "~/my tools/example", "./my tools/example"} {
		if got, err := r.LookPath(name); got != want || err != nil {
			t.Errorf("LookPath(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	if err := os.Chmod(want, 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", home, want, "~/missing"} {
		if _, err := r.LookPath(name); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("LookPath(%q) error = %v", name, err)
		}
	}
}

func TestEffectiveExecuteAccess(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may execute owner-inaccessible files")
	}
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("PATH", first+":"+second)
	path := writeTool(t, filepath.Join(first, "stage-test-tool"), "")
	if err := os.Chmod(path, 0601); err != nil {
		t.Fatal(err)
	}
	want := writeTool(t, filepath.Join(second, "stage-test-tool"), "")
	if got, err := Process().LookPath("stage-test-tool"); got != want || err != nil {
		t.Fatalf("LookPath = %q, %v; want %q", got, err, want)
	}
}

func TestEnv(t *testing.T) {
	env := []string{"PATH=/old", "OTHER=a=b", "PATH_BACKUP=keep", "PATH=/other"}
	before := slices.Clone(env)
	path := strings.Join([]string{"/process", ".", "", "/shim", "/process", "/with spaces"}, ":")
	for dir, wantPath := range map[string]string{
		"/shim": "/shim:/process:/with spaces",
		"":      "/process:/shim:/with spaces",
	} {
		got := Env(env, path, dir)
		want := []string{"OTHER=a=b", "PATH_BACKUP=keep", "PATH=" + wantPath}
		if !slices.Equal(got, want) || !slices.Equal(env, before) {
			t.Errorf("Env(%q) = %q, input = %q; want %q", dir, got, env, want)
		}
	}
}
