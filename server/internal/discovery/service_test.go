package discovery_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/dbtest"
	"github.com/flexdinesh/stage/server/internal/discovery"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/startuptrace"
)

type inventoryAdapter struct {
	execution.Adapter
	path string
}

func (a inventoryAdapter) Workspaces(context.Context) ([]execution.WorkspaceInfo, error) {
	return []execution.WorkspaceInfo{{ID: "workspace", WorkspaceRoot: a.path, Local: true}}, nil
}

func TestTraceOnlyCoversInitialLocalDiscovery(t *testing.T) {
	ctx := t.Context()
	var testDB dbtest.DB
	store := db.NewStore(testDB.Reset(t))
	pairing, err := store.CreatePairing(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := store.RedeemPairing(ctx, pairing.Code, "remote", "test")
	if err != nil {
		t.Fatal(err)
	}
	install := func(host *machine.Local, path string) int64 {
		t.Helper()
		conn, err := store.SwitchInstance(ctx, host.ID(), harness.Descriptor{Kind: "test-inventory"}, path, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		host.Install(conn.New, conn.New, inventoryAdapter{path: path})
		return conn.New
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, alias := filepath.Join(root, "repo"), filepath.Join(root, "alias")
	metadata, dotGit := filepath.Join(root, "metadata"), filepath.Join(repo, ".git")
	for _, dir := range []string{metadata, repo} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(metadata, dotGit); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(metadata, "config")
	if err := os.WriteFile(config, []byte("[remote \"origin\"]\n  url = https://stage-secret@example.com/owner/repo.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	local := machine.NewLocal(db.LocalMachine, harness.Profile{}, nil)
	remote := machine.NewLocal(grant.MachineID, harness.Profile{}, nil)
	local.Install(dbtest.T3Connection, dbtest.T3Connection, inventoryAdapter{path: alias})
	remoteID := install(remote, alias)
	conns := machine.NewConnections(store, machine.MustSet(local, remote), nil)
	service := discovery.New(discovery.Options{Store: store, Connections: conns, Reader: discovery.NewReader(store, conns)})
	service.FullSyncEvery = time.Hour
	synced := make(chan int64, 8)
	service.OnConnectionSynced = func(_ context.Context, id int64, _ time.Time) error {
		synced <- id
		return nil
	}
	traceStore, err := startuptrace.ForHome(t.TempDir(), "linux")
	if err != nil {
		t.Fatal(err)
	}
	if err := traceStore.Arm(); err != nil {
		t.Fatal(err)
	}
	capture, err := traceStore.Start()
	if err != nil || capture == nil {
		t.Fatalf("start trace: capture available=%v, err=%v", capture != nil, err)
	}
	defer capture.Close()
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.Run(capture.Context(runCtx))
	}()
	defer func() { cancel(); <-done }()
	waitFor := func(ids ...int64) {
		t.Helper()
		pending := make(map[int64]bool, len(ids))
		for _, id := range ids {
			pending[id] = true
		}
		for len(pending) > 0 {
			select {
			case id := <-synced:
				delete(pending, id)
			case <-runCtx.Done():
				t.Fatalf("waiting for connections %v: %v", pending, runCtx.Err())
			}
		}
	}
	waitFor(dbtest.T3Connection, remoteID)
	lateID := install(local, alias)
	service.Kick()
	waitFor(dbtest.T3Connection, remoteID, lateID)
	cancel()
	<-done

	var report bytes.Buffer
	if err := traceStore.WriteReport(&report); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(report.Bytes(), []byte("stage-secret")) {
		t.Fatal("trace exposed Git config contents")
	}
	type event struct {
		ID                                          uint64
		Connection                                  int64
		Event, Phase, Operation, Path, ResolvedPath string
	}
	starts := map[uint64]event{}
	ends := map[uint64]event{}
	scanner := bufio.NewScanner(&report)
	for scanner.Scan() {
		var e event
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		switch e.Event {
		case "begin":
			if e.Connection != dbtest.T3Connection || e.Phase != "discovery" {
				t.Fatalf("traced operation outside the initial local sync: %+v", e)
			}
			starts[e.ID] = e
		case "end":
			ends[e.ID] = e
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	matches := map[string][]string{}
	for id, start := range starts {
		end, ok := ends[id]
		if !ok {
			t.Fatalf("operation has no end: %+v", start)
		}
		switch start.Operation {
		case "syncConnection", "harness.Workspaces":
			matches[start.Operation] = append(matches[start.Operation], start.Path)
		case "workspace.EvalSymlinks", "gitmeta.EvalSymlinks":
			matches[start.Operation] = append(matches[start.Operation], start.Path, end.ResolvedPath)
		case "gitmeta.Read":
			matches[start.Operation] = append(matches[start.Operation], start.Path)
		}
	}
	want := map[string][]string{
		"syncConnection":         {""},
		"harness.Workspaces":     {""},
		"workspace.EvalSymlinks": {alias, repo},
		"gitmeta.EvalSymlinks":   {dotGit, metadata},
		"gitmeta.Read":           {config},
	}
	if !reflect.DeepEqual(matches, want) {
		t.Fatalf("trace operations %v, want %v", matches, want)
	}
}
