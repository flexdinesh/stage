package worker_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/worker"
)

func newKey(t *testing.T, m *mainServer) string {
	t.Helper()
	k, err := m.client().CreateEnrollmentKey(context.Background(), client.EnrollmentKeyInput{Label: "boot"})
	if err != nil {
		t.Fatal(err)
	}
	if k.URL != m.url || !strings.Contains(k.Command, "--key-file") {
		t.Fatalf("key %+v", k)
	}
	return k.Key
}

// runOnline runs the worker on cfgPath, its gateway on a socket in short,
// until it is online; stop ends it.
func runOnline(t *testing.T, short, cfgPath string) (stop func()) {
	t.Helper()
	ls, err := listen.ParseList("unix:" + filepath.Join(short, "gw.sock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	online := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- worker.Run(ctx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), Listen: ls, MinBackoff: 20 * time.Millisecond, MaxBackoff: 100 * time.Millisecond,
			OnState: func(s worker.State) {
				if s.State == worker.StateOnline {
					select {
					case online <- struct{}{}:
					default:
					}
				}
			}})
	}()
	select {
	case <-online:
	case err := <-done:
		cancel()
		t.Fatalf("worker exited: %v", err)
	case <-time.After(20 * time.Second):
		cancel()
		t.Fatal("worker not online")
	}
	return func() {
		cancel()
		<-done
	}
}

// TestEnrollmentKeyJoinIsIdempotent: one command on every boot (ADR 0034).
// A joined worker changes nothing; a removed one rejoins as its machine; a
// rebuilt one with the same --id and no worker dir rejoins as the same
// machine with a new token while its old worker is gone, and is refused while
// that worker is still connected.
func TestEnrollmentKeyJoinIsIdempotent(t *testing.T) {
	short := isolate(t)
	m := newMain(t, short)
	ctx := context.Background()
	key := newKey(t, m)
	noOSID := func() string { return "" }

	// A volume: no OS machine id, the worker dir persists.
	cfgPath := filepath.Join(t.TempDir(), worker.ConfigFile)
	opts := worker.JoinOptions{URL: m.url + "/", Key: key, ConfigPath: cfgPath, Label: "pod", HostID: noOSID}
	first, err := worker.JoinMachine(ctx, opts)
	if err != nil || first.AlreadyJoined || first.Restored || first.Rotated || first.Label != "pod" {
		t.Fatalf("first join %+v, %v", first, err)
	}
	hostID := filepath.Join(filepath.Dir(cfgPath), worker.HostIDFile)
	if st, err := os.Stat(hostID); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("host id file %v, %v", st, err)
	}
	again, err := worker.JoinMachine(ctx, opts)
	if err != nil || !again.AlreadyJoined || again.MachineID != first.MachineID || again.Token != first.Token {
		t.Fatalf("second join %+v, %v", again, err)
	}
	// Removed on the server: the next boot rejoins as the same machine (the
	// host id file survives).
	if err := m.client().RemoveMachine(ctx, first.MachineID); err != nil {
		t.Fatal(err)
	}
	back, err := worker.JoinMachine(ctx, opts)
	if err != nil || !back.Restored || back.MachineID != first.MachineID || back.Token == first.Token {
		t.Fatalf("join after removal %+v, %v", back, err)
	}
	if _, err := os.Stat(hostID); err != nil {
		t.Fatalf("host id file after rejoin: %v", err)
	}

	// No volume: each boot starts with an empty worker dir; --id names the
	// machine.
	boot := func() worker.JoinOptions {
		return worker.JoinOptions{URL: m.url, Key: key, ID: "pod-7", ConfigPath: filepath.Join(t.TempDir(), worker.ConfigFile), HostID: noOSID}
	}
	b1 := boot()
	pod, err := worker.JoinMachine(ctx, b1)
	if err != nil || pod.MachineID == first.MachineID {
		t.Fatalf("pod join %+v, %v", pod, err)
	}
	b2 := boot()
	rebuilt, err := worker.JoinMachine(ctx, b2)
	if err != nil || !rebuilt.Rotated || rebuilt.MachineID != pod.MachineID {
		t.Fatalf("rebuilt pod %+v, %v; want machine %d rotated", rebuilt, err, pod.MachineID)
	}
	if again, err := worker.JoinMachine(ctx, b1); err != nil || again.AlreadyJoined || !again.Rotated {
		t.Fatalf("old pod's revoked config %+v, %v; want a fresh rotation", again, err)
	}

	// While a worker with that identity is connected, another one waits, then
	// gives up.
	stop := runOnline(t, short, b1.ConfigPath)
	defer stop()
	b3 := boot()
	b3.Wait = 2 * time.Second
	var slept []time.Duration
	b3.Sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	}
	if _, err := worker.JoinMachine(ctx, b3); err == nil || !strings.Contains(err.Error(), "still connected") {
		t.Fatalf("join while connected: %v", err)
	}
	if len(slept) == 0 {
		t.Fatal("join did not retry while the other worker was connected")
	}
	if _, err := os.Stat(b3.ConfigPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("config written after a refused join: %v", err)
	}
}

// TestEnrollmentKeyErrors: an unusable key names the fix; a key needs a
// server URL, not a pairing link.
func TestEnrollmentKeyErrors(t *testing.T) {
	short := isolate(t)
	m := newMain(t, short)
	ctx := context.Background()
	cfgPath := filepath.Join(t.TempDir(), worker.ConfigFile)
	if _, err := worker.Join(ctx, worker.JoinOptions{URL: m.url, Key: "stage_ek_1_nope", ConfigPath: cfgPath}); err == nil || !strings.Contains(err.Error(), "stage machine key add") {
		t.Fatalf("bad key: %v", err)
	}
	if _, err := worker.Join(ctx, worker.JoinOptions{URL: m.url, Key: "stage_pc_1_x", ConfigPath: cfgPath}); err == nil || !strings.Contains(err.Error(), "stage_ek_") {
		t.Fatalf("pairing code as key: %v", err)
	}
	if _, err := worker.Join(ctx, worker.JoinOptions{URL: "ftp://x", Key: "stage_ek_1_x", ConfigPath: cfgPath}); err == nil {
		t.Fatal("ftp server URL accepted")
	}
	if _, err := os.Stat(cfgPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("config written after failed joins: %v", err)
	}
}
