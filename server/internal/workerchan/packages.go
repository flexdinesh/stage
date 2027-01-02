package workerchan

import "github.com/flexdinesh/stage/server/internal/packages"

// KindWorkerPackages (main -> worker) lists the worker machine's packages
// with their state and the commands it can run for them (ADR 0051).
const KindWorkerPackages = "worker.packages"

// PackagesReply is KindWorkerPackages's result.
type PackagesReply struct {
	Packages []packages.Status `json:"packages"`
}
