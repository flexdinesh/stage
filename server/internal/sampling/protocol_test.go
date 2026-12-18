package sampling

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

func TestRecordCaptureTimeIsLocal(t *testing.T) {
	observed := time.Unix(100, 0).UTC()
	captured := observed.Add(time.Minute)
	local := Record{ObservedAt: observed, CapturedAt: captured}
	if !local.CaptureTime().Equal(captured) {
		t.Fatal("a bridge sample must retain its local receipt time")
	}
	raw, err := json.Marshal(local)
	if err != nil {
		t.Fatal(err)
	}
	var remote Record
	if err := contract.DecodeStrict(raw, &remote); err != nil {
		t.Fatal(err)
	}
	if !remote.CapturedAt.IsZero() || !remote.CaptureTime().Equal(observed) {
		t.Fatalf("wire record carried a local receipt time: %s", raw)
	}
	if err := contract.DecodeStrict([]byte(`{"capturedAt":"2026-01-01T00:00:00Z"}`), &remote); err == nil {
		t.Fatal("a worker must not be able to set the local receipt time")
	}
}
