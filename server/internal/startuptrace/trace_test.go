package startuptrace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOneStartupAcrossProcesses(t *testing.T) {
	home := t.TempDir()
	s, err := ForHome(home, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Arm(); err != nil {
		t.Fatal(err)
	}
	var outputs [2]bytes.Buffer
	var children [2]*exec.Cmd
	for i := range children {
		children[i] = traceChild(t, home, "claim")
		children[i].Stdout = &outputs[i]
		if err := children[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	for _, child := range children {
		if err := child.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	got := []string{outputs[0].String(), outputs[1].String()}
	slices.Sort(got)
	if !slices.Equal(got, []string{"claimed\n", "idle\n"}) {
		t.Fatalf("two competing starts returned %q", got)
	}
	if events := readEvents(t, s); events[0].Event != "startup" || events[0].PID == os.Getpid() {
		t.Fatalf("report missing child startup: %+v", events)
	}
}

func TestBlockedOperationIsReadable(t *testing.T) {
	home := t.TempDir()
	s, err := ForHome(home, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Arm(); err != nil {
		t.Fatal(err)
	}
	c, err := s.Start()
	if err != nil || c == nil {
		t.Fatalf("start: %v, %v", c, err)
	}
	defer c.Close()
	path := filepath.Join(home, "workspaces", "example")
	failedPath := filepath.Join(home, "Documents", "fixture")
	ctx := WithConnection(c.Context(t.Context()), 37)
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		op := Begin(ctx, "workspace", "resolve", path)
		close(entered)
		<-release
		op.End(&fs.PathError{Op: "lstat", Path: failedPath, Err: fmt.Errorf("private error text: %w", fs.ErrPermission)}, "")
		close(done)
	}()
	<-entered
	out, childErr := traceChild(t, home, "show").Output()
	close(release)
	<-done
	if childErr != nil {
		t.Fatal(childErr)
	}
	live := decodeEvents(t, out)
	if len(live) != 2 || live[0].PID != os.Getpid() || live[1].Event != "begin" || live[1].Operation != "resolve" || live[1].Path != path || live[1].Connection != 37 {
		t.Fatalf("blocked operation was not visible: %+v", live)
	}
	completed := readEvents(t, s)
	if len(completed) != 3 || completed[2].ID != live[1].ID || completed[2].Result != "permission_denied" || completed[2].ErrorPath != failedPath || completed[2].DurationNS == nil {
		t.Fatalf("missing result for blocked operation: %+v", completed)
	}
	var report bytes.Buffer
	if err := s.WriteReport(&report); err != nil || bytes.Contains(report.Bytes(), []byte("private error text")) {
		t.Fatalf("result exposed raw error or could not be read: %s, %v", &report, err)
	}
	if info, err := os.Stat(filepath.Join(s.dir, reportFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("report is not private: %v, %v", info, err)
	}
	if op := Begin(Without(ctx), "workspace", "untraced", path); op != nil {
		t.Fatal("suppressed context recorded an operation")
	}
}

func TestExpiredAndCanceledRequests(t *testing.T) {
	s := Store{dir: filepath.Join(t.TempDir(), "trace")}
	if err := s.Arm(); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-requestAge - time.Minute)
	if err := os.Chtimes(filepath.Join(s.dir, requestFile), expired, expired); err != nil {
		t.Fatal(err)
	}
	if c, err := s.Start(); c != nil || err != nil {
		t.Fatalf("expired request started: %v, %v", c, err)
	}
	if err := s.Arm(); err != nil {
		t.Fatal(err)
	}
	if canceled, err := s.Cancel(); !canceled || err != nil {
		t.Fatalf("cancel: %v, %v", canceled, err)
	}
	if c, err := s.Start(); c != nil || err != nil {
		t.Fatalf("canceled request started: %v, %v", c, err)
	}
	if err := s.WriteReport(&bytes.Buffer{}); !errors.Is(err, ErrNoReport) {
		t.Fatalf("show before any capture: %v", err)
	}
}

func TestCaptureLimits(t *testing.T) {
	t.Run("size", func(t *testing.T) {
		s := Store{dir: filepath.Join(t.TempDir(), "trace")}
		if err := s.Arm(); err != nil {
			t.Fatal(err)
		}
		c, err := s.Start()
		if err != nil || c == nil {
			t.Fatalf("start: %v, %v", c, err)
		}
		defer c.Close()
		ctx := c.Context(t.Context())
		for range 6 {
			Begin(ctx, "workspace", "path", strings.Repeat("a", maxBytes/4)).End(nil, "")
		}
		info, err := os.Stat(filepath.Join(s.dir, reportFile))
		if err != nil || info.Size() > maxBytes {
			t.Fatalf("capture exceeds size limit: %v, %v", info, err)
		}
		got := readEvents(t, s)
		if got[len(got)-1].Result != "size_limit" {
			t.Fatalf("expected size limit, got %+v", got[len(got)-1])
		}
	})
	t.Run("time", func(t *testing.T) {
		s := Store{dir: filepath.Join(t.TempDir(), "trace")}
		if err := os.Mkdir(s.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		c, err := newCapture(s.dir, filepath.Join(s.dir, reportFile), time.Millisecond)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		deadline := time.Now().Add(time.Second)
		for {
			got := readEvents(t, s)
			if got[len(got)-1].Result == "time_limit" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("capture did not stop at the time limit")
			}
			time.Sleep(time.Millisecond)
		}
		if op := Begin(c.Context(t.Context()), "workspace", "late", ""); op != nil {
			t.Fatal("recorded after time limit")
		}
	})
}

func TestCancelRacingStartup(t *testing.T) {
	s := Store{dir: filepath.Join(t.TempDir(), "trace")}
	if err := s.Arm(); err != nil {
		t.Fatal(err)
	}
	cancelled := make(chan bool, 1)
	go func() {
		ok, err := s.Cancel()
		if err != nil {
			t.Error(err)
		}
		cancelled <- ok
	}()
	c, err := s.Start()
	defer c.Close()
	if canceled := <-cancelled; err != nil || canceled == (c != nil) {
		t.Fatalf("want exactly one of cancel or claim, got cancel=%v, claim=%v, err=%v", canceled, c != nil, err)
	}
}

func traceChild(t *testing.T, home, action string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestTraceProcess$")
	cmd.Env = append(os.Environ(), "STAGE_TRACE_TEST_HOME="+home, "STAGE_TRACE_TEST_ACTION="+action)
	cmd.Stderr = os.Stderr
	return cmd
}

func TestTraceProcess(t *testing.T) {
	action := os.Getenv("STAGE_TRACE_TEST_ACTION")
	if action == "" {
		return
	}
	s, err := ForHome(os.Getenv("STAGE_TRACE_TEST_HOME"), runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	switch action {
	case "claim":
		c, err := s.Start()
		if err != nil {
			t.Fatal(err)
		}
		if c == nil {
			fmt.Println("idle")
		} else {
			c.Close()
			fmt.Println("claimed")
		}
	case "show":
		if err := s.WriteReport(os.Stdout); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("unknown trace process action")
	}
	os.Exit(0)
}

func readEvents(t *testing.T, s Store) []event {
	t.Helper()
	var b bytes.Buffer
	if err := s.WriteReport(&b); err != nil {
		t.Fatal(err)
	}
	return decodeEvents(t, b.Bytes())
}

func decodeEvents(t *testing.T, b []byte) []event {
	t.Helper()
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 4096), maxBytes)
	var out []event
	for s.Scan() {
		var e event
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
