//go:build unix

package toolpath

import (
	"bufio"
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
			t.Setenv("TOOLPATH_TEST_FIFO", fifo)
			helper := writeTool(t, filepath.Join(dir, "hanging"), `#!/bin/sh
exec 4>"$TOOLPATH_TEST_FIFO"
/bin/sleep 30 &
echo started >&4
wait
`)
			id := writeTool(t, filepath.Join(dir, "id"), "#!/bin/sh\necho example\n")
			t.Setenv("SHELL", helper)
			// The probe's time is up once its child runs, however long
			// that took.
			ctx, expire := context.WithCancel(t.Context())
			defer expire()
			var expired time.Time
			type read struct {
				got string
				err error
			}
			done := make(chan read, 1)
			go func() {
				pipe, err := os.Open(fifo) // waits for the helper to open it
				if err != nil {
					done <- read{err: err}
					return
				}
				defer pipe.Close()
				r := bufio.NewReader(pipe)
				started, err := r.ReadString('\n')
				expired = time.Now()
				expire()
				if err != nil {
					done <- read{started, err}
					return
				}
				// The child inherited fd 4. EOF proves it released that fd.
				rest, err := io.ReadAll(r)
				done <- read{started + string(rest), err}
			}()
			if command == "shell" {
				if _, err := LoginShell(ctx, os.Getenv); !errors.Is(err, context.Canceled) {
					t.Fatalf("LoginShell error = %v", err)
				}
			} else if got := darwinShell(ctx, id, helper); got != "/bin/zsh" {
				t.Fatalf("dscl timeout fallback = %q", got)
			}
			returned := time.Now()
			select {
			case r := <-done:
				if r.err != nil || r.got != "started\n" {
					t.Fatalf("child pipe = %q, %v; expected startup then EOF", r.got, r.err)
				}
			case <-time.After(10 * time.Second): // well under the child's sleep
				t.Fatal("a child still holds the pipe")
			}
			if late := returned.Sub(expired); late > 10*time.Second {
				t.Fatalf("probe exceeded deadline by %s", late)
			}
		})
	}
}
