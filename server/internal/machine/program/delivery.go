package program

import (
	"encoding/json"

	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/machine"
)

const (
	ProbeKind = "consumer.probe"
	UseKind   = "consumer.use"
	UsePath   = "/api/worker/consume"
)

// Probe contains server-resolved public facts. Target commits to the exact
// policy at both ends, including the command and registration.
type Probe struct {
	Target  string               `json:"target"`
	Channel string               `json:"channel"`
	Kind    string               `json:"kind"`
	Session execution.SessionRef `json:"session"`
}

// Use is also the HPKE context. A reply cannot move to another invocation.
type Use struct {
	Probe
	Source    machine.ProposalPin `json:"source"`
	Task      int64               `json:"task"`
	Attempt   int                 `json:"attempt"`
	Revision  string              `json:"revision"`
	Execution string              `json:"execution"`
}

func (u Use) Info() []byte {
	data, _ := json.Marshal(u)
	return append([]byte("stage/worker/consume/v1\x00"), data...)
}

type Accept struct {
	Call      string `json:"call"`
	Execution string `json:"execution"`
	Key       []byte `json:"key"`
}
