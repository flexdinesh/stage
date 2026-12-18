package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/buildinfo"
)

// version --json carries the release stamp only when a build set it.
func TestThisBuildStamp(t *testing.T) {
	old := buildinfo.Stamp
	t.Cleanup(func() { buildinfo.Stamp = old })

	buildinfo.Stamp = ""
	out, err := json.Marshal(ThisBuild(RoleServer, 1))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `"build"`) {
		t.Fatalf("unstamped build reports build: %s", out)
	}

	buildinfo.Stamp = "stage-build/1 identity=stage version=1.2.3 commit=abc;"
	if got := ThisBuild(RoleServer, 1).Build; got != buildinfo.Stamp {
		t.Fatalf("Build = %q, want the stamp", got)
	}
}

func TestProductBuild(t *testing.T) {
	server := ThisBuild(RoleServer, 123)
	if server.Product != "stage" || server.ServiceUnit != "stage.service" || server.Schema != 123 || len(server.Engines) == 0 {
		t.Fatalf("full build: %+v", server)
	}
	worker := ThisBuild(RoleWorker, 123)
	if worker.Product != "worker" || worker.ServiceUnit != "stage-worker.service" || worker.ServiceLabel != "io.github.flexdinesh.stage.worker" {
		t.Fatalf("worker build: %+v", worker)
	}
	data, err := json.Marshal(worker)
	if err != nil || strings.Contains(string(data), `"schema"`) || strings.Contains(string(data), `"engines"`) {
		t.Fatalf("worker reported database metadata: %s %v", data, err)
	}
}
