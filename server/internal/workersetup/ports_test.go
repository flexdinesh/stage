package workersetup_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/workerchan"
	"github.com/flexdinesh/stage/server/internal/workersetup"
)

// An older main server does not know the call: pairing goes on unchecked.
func TestHeldElsewhere(t *testing.T) {
	var reply json.RawMessage
	var fail error
	p := workersetup.Ports{Call: func(_ context.Context, kind string, body any) (json.RawMessage, error) {
		if r, ok := body.(remote.HeldRequest); kind != remote.KindIdentityHeld || !ok || r != (remote.HeldRequest{Kind: "t3", Identity: "env-a"}) {
			t.Errorf("call %s %+v", kind, body)
		}
		return reply, fail
	}}
	reply = json.RawMessage(`{"machine":"devbox"}`)
	if got, err := p.HeldElsewhere(t.Context(), "t3", "env-a"); err != nil || got != "devbox" {
		t.Fatal(got, err)
	}
	reply, fail = nil, &workerchan.RemoteError{Code: workerchan.CodeUnknownKind, Message: "unknown kind"}
	if got, err := p.HeldElsewhere(t.Context(), "t3", "env-a"); err != nil || got != "" {
		t.Fatal(got, err)
	}
	fail = &workerchan.RemoteError{Code: remote.CodeInvalid, Message: "bad"}
	var invalid *contract.InvalidError
	if _, err := p.HeldElsewhere(t.Context(), "t3", "env-a"); !errors.As(err, &invalid) {
		t.Fatal(err)
	}
}
