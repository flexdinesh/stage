package agenttools_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/db"
)

func TestDeleteAttachmentTool(t *testing.T) {
	e := newEnv(t)
	cs := connect(t, &agenttools.Ops{Client: e.client})
	a, err := e.client.Upload(context.Background(), "shot.png", pngBytes)
	if err != nil {
		t.Fatal(err)
	}
	var deleted agenttools.DeletedOut
	mustCall(t, cs, "delete_attachment", map[string]any{"id": a.ID}, &deleted)
	if !deleted.Deleted || deleted.ID != a.ID {
		t.Fatalf("delete_attachment %+v", deleted)
	}
	if _, err := e.store.GetAttachment(context.Background(), a.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("attachment still stored: %v", err)
	}
	if msg := call(t, cs, "delete_attachment", map[string]any{"id": a.ID}, nil); !strings.Contains(strings.ToLower(msg), "not found") {
		t.Fatalf("second delete: %q", msg)
	}
}
