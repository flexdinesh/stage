//go:build unix

package toolpath

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLoginShellNoisyStartup(t *testing.T) {
	dir := t.TempDir()
	// Exercise the actual shell command with no system tools on PATH.
	path := filepath.Join(dir, "package manager bin ") + ":" + filepath.Join(dir, "with\nnewline")
	t.Setenv("TOOLPATH_TEST_PATH", path)
	shell := writeTool(t, filepath.Join(dir, "login shell"), `#!/bin/sh
[ "$1" = -ilc ] || exit 2
exec 3>&-
printf 'noise\0'
printf '%8192s' noise
printf 'rc banner without a newline'
echo 'rc warning' >&2
export PATH="$TOOLPATH_TEST_PATH"
eval "$2"
printf '%131072s' 'logout noise'
`)
	t.Setenv("SHELL", shell)
	got, err := LoginShell(t.Context(), os.Getenv)
	if got != path || err != nil {
		t.Fatalf("LoginShell = %q, %v; want %q", got, err, path)
	}
}

func TestLoginShellLeavesSuccessfulStartupJobRunning(t *testing.T) {
	dir := t.TempDir()
	done := filepath.Join(dir, "done")
	t.Setenv("TOOLPATH_TEST_DONE", done)
	t.Setenv("SHELL", writeTool(t, filepath.Join(dir, "shell"), `#!/bin/sh
(/bin/sleep 0.2; echo done > "$TOOLPATH_TEST_DONE") &
eval "$2"
`))
	if _, err := LoginShell(t.Context(), os.Getenv); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		if _, err := os.Stat(done); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("background job did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDarwinAccountShell(t *testing.T) {
	dir := t.TempDir()
	id := writeTool(t, filepath.Join(dir, "id"), "#!/bin/sh\n[ \"$1\" = -un ] && echo example\n")
	dscl := writeTool(t, filepath.Join(dir, "dscl"), `#!/bin/sh
[ "$*" = ". -read /Users/example UserShell" ] || exit 2
echo "$TOOLPATH_TEST_DSCL"
`)
	for _, tc := range []struct{ output, want string }{
		{"UserShell: /opt/fish", "/opt/fish"},
		{"UserShell: ", "/bin/zsh"},
		{"Unexpected attribute: /opt/fish", "/bin/zsh"},
	} {
		t.Setenv("TOOLPATH_TEST_DSCL", tc.output)
		if got := darwinShell(t.Context(), id, dscl); got != tc.want {
			t.Errorf("dscl returned %q, shell = %q; want %q", tc.output, got, tc.want)
		}
	}
	if got := darwinShell(t.Context(), id, filepath.Join(dir, "missing")); got != "/bin/zsh" {
		t.Fatalf("missing dscl fallback = %q", got)
	}
}

func TestProbeDeadlineKillsChildren(t *testing.T) {
	for _, command := range []string{"shell", "dscl"} {
		t.Run(command, func(t *testing.T) {
			dir := t.TempDir()
			fifo := filepath.Join(dir, "child-fd")
			if err := syscall.Mkfifo(fifo, 0600); err != nil {
				t.Fatal(err)
			}
			pipe, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer pipe.Close()
			// macOS FIFOs take no read deadline: block and time out below.
			if err := syscall.SetNonblock(int(pipe.Fd()), false); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TOOLPATH_TEST_FIFO", fifo)
			helper := writeTool(t, filepath.Join(dir, "hanging"), `#!/bin/sh
exec 4>"$TOOLPATH_TEST_FIFO"
/bin/sleep 10 &
echo started >&4
wait
`)
			id := writeTool(t, filepath.Join(dir, "id"), "#!/bin/sh\necho example\n")
			t.Setenv("SHELL", helper)
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			start := time.Now()
			if command == "shell" {
				if _, err := LoginShell(ctx, os.Getenv); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("LoginShell error = %v", err)
				}
			} else if got := darwinShell(ctx, id, helper); got != "/bin/zsh" {
				t.Fatalf("dscl timeout fallback = %q", got)
			}
			if elapsed := time.Since(start); elapsed > 3*time.Second {
				t.Fatalf("probe exceeded deadline by %s", elapsed-500*time.Millisecond)
			}
			// The child inherited fd 4. EOF proves it released that fd.
			type read struct {
				got []byte
				err error
			}
			done := make(chan read, 1)
			go func() {
				got, err := io.ReadAll(pipe)
				done <- read{got, err}
			}()
			select {
			case r := <-done:
				if r.err != nil || string(r.got) != "started\n" {
					t.Fatalf("child pipe = %q, %v; expected startup then EOF", r.got, r.err)
				}
			case <-time.After(time.Second):
				t.Fatal("a child still holds the pipe")
			}
		})
	}
}
