package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// packagesTimeout leaves a worker's check time to answer.
const packagesTimeout = packages.CheckTimeout + 10*time.Second

// machinePackages is GET /api/machines/{id}/packages: what the machine offers,
// for a person who may run commands on it (docs/adr/0051-machine-packages.md).
func (s *server) machinePackages(w http.ResponseWriter, r *http.Request) error {
	if !personOnly(w, r, "Only people set up machines, in Stage.") {
		return nil
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	v, _ := db.WorkViewerFrom(r.Context())
	if access, err := s.Store.ElevatedAccess(r.Context(), id); err != nil {
		return err
	} else if v.Agent || !access.Use {
		return db.ErrNotFound
	}
	if _, err := s.Store.GetMachineInfo(r.Context(), id); err != nil {
		return err
	}
	if id == s.Engine.Connections.Machines().DefaultID() {
		writeJSON(w, http.StatusOK, workerchan.PackagesReply{Packages: s.Packages(r.Context())})
		return nil
	}
	raw, err := s.Channels.CallRequiringKind(r.Context(), id, workerchan.KindWorkerPackages, workerchan.KindWorkerPackages, nil, packagesTimeout)
	if err != nil {
		return writeWorkerCallError(w, err)
	}
	var reply workerchan.PackagesReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, reply)
	return nil
}
