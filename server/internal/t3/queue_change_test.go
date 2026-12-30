package t3

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/flexdinesh/stage/server/internal/execution"
)

func TestQueueEditAndReorderUseAdvertisedActions(t *testing.T) {
	current := `{"type":"object","properties":{"action":{"type":"string","enum":["list","read","edit","cancel","reorder","promote_to_steer"]}}}`
	older := `{"type":"object","properties":{"action":{"type":"string","enum":["list","cancel","promote_to_steer"]}}}`
	for _, tc := range []struct {
		name, schema  string
		edit, reorder bool
	}{
		{name: "t3 0.1.13", schema: current, edit: true, reorder: true},
		{name: "older queue tool", schema: older},
		{name: "no action enum", schema: `{"type":"object"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeT3(t)
			capabilitiesTool(f)
			f.schemas[queueTool] = json.RawMessage(tc.schema)
			for _, tool := range []string{queueTool, "t3_thread_read"} {
				f.tool(tool, func(map[string]any) (*mcp.CallToolResult, error) {
					return nil, errors.New("feature discovery should only list this tool")
				})
			}
			a := NewAdapter(newTestClient(t, f, f.adminToken, NewMemoryTokenStore()))
			features, err := a.Features(ctxT(t))
			if err != nil {
				t.Fatal(err)
			}
			edit, reorder := features.Operations[execution.OpQueueEdit], features.Operations[execution.OpQueueReorder]
			if edit.Available != tc.edit || reorder.Available != tc.reorder ||
				!tc.edit && edit.Reason != "Update T3 to edit queued messages in Stage." ||
				!tc.reorder && reorder.Reason != "Update T3 to reorder queued messages in Stage." {
				t.Fatalf("edit %+v, reorder %+v", edit, reorder)
			}
			if !features.Operations[execution.OpQueueManage].Available {
				t.Fatal("queue management depends only on the tool")
			}
		})
	}
}

// The native messages below were captured from t3 0.1.13 t3_queue.
func TestMCPQueueEditAndReorder(t *testing.T) {
	const run, other = "run:thread:t:ordinal:2", "run:thread:t:ordinal:4"
	for _, tc := range []struct {
		name, action, before, text, message string
		args                                map[string]any
		want                                error
	}{
		{name: "edit", action: "edit", text: "revised", args: map[string]any{"text": "revised"}},
		{name: "edit gone", action: "edit", text: "revised", args: map[string]any{"text": "revised"},
			message: "Run " + run + " is not queued.", want: execution.ErrNotFound},
		{name: "edit empty", action: "edit", text: " ", args: map[string]any{"text": " "},
			message: "Queued run " + run + " cannot be edited to an empty message.", want: &execution.Invalid{}},
		{name: "move before", action: "reorder", before: other, args: map[string]any{"beforeRunId": other}},
		{name: "move to end", action: "reorder", args: map[string]any{"beforeRunId": nil}},
		{name: "move gone", action: "reorder", args: map[string]any{"beforeRunId": nil},
			message: "Run " + run + " is not queued.", want: execution.ErrNotFound},
		{name: "target gone", action: "reorder", before: other, args: map[string]any{"beforeRunId": other},
			message: "Queue target " + other + " is not queued.", want: &execution.Busy{}},
		{name: "already in place", action: "reorder", before: other, args: map[string]any{"beforeRunId": other},
			message: "Command produced no domain events."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeT3(t)
			f.tool(queueTool, func(args map[string]any) (*mcp.CallToolResult, error) {
				want := map[string]any{"threadId": "thread-1", "queuedRunId": run, "action": tc.action}
				maps.Copy(want, tc.args)
				if !maps.Equal(args, want) {
					return nil, fmt.Errorf("queue request %v, want %v", args, want)
				}
				if tc.message == "" {
					return structured(`{"sequence":40}`), nil
				}
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{
					Text: fmt.Sprintf(`{"_tag":"OrchestratorMcpFailure","code":"orchestration_error","message":%q}`, tc.message),
				}}}, nil
			})
			a := NewAdapter(newTestClient(t, f, f.adminToken, NewMemoryTokenStore()))
			ref := execution.SessionRef{ConnectionID: 1, ExternalSessionID: "thread-1"}
			var err error
			if tc.action == "edit" {
				err = a.EditQueued(ctxT(t), ref, run, tc.text)
			} else {
				err = a.MoveQueued(ctxT(t), ref, run, tc.before)
			}
			var busy *execution.Busy
			var invalid *execution.Invalid
			switch tc.want.(type) {
			case *execution.Busy:
				if !errors.As(err, &busy) || busy.Reason == "" {
					t.Fatalf("error = %v, want busy", err)
				}
			case *execution.Invalid:
				if !errors.As(err, &invalid) || invalid.Reason != "message text is required" {
					t.Fatalf("error = %v, want invalid text", err)
				}
			default:
				if !errors.Is(err, tc.want) {
					t.Fatalf("error = %v, want %v", err, tc.want)
				}
			}
		})
	}
}

func TestQueueEditAndReorderOnFake(t *testing.T) {
	f := NewFake()
	a := NewAdapter(f)
	ref := interactionThread(t, f)
	ctx := t.Context()
	for _, prompt := range []string{"first", "second", "third"} {
		if err := a.Send(ctx, ref, execution.Message{Text: prompt, Delivery: execution.DeliveryQueue}); err != nil {
			t.Fatal(err)
		}
	}
	queued, err := a.Queued(ctx, ref)
	if err != nil || len(queued) != 3 {
		t.Fatalf("queue = %+v, %v", queued, err)
	}
	first, second, third := queued[0].ID, queued[1].ID, queued[2].ID
	texts := func() []string {
		t.Helper()
		items, err := a.Queued(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.Text)
		}
		return out
	}
	if err := a.EditQueued(ctx, ref, second, "second, revised"); err != nil {
		t.Fatal(err)
	}
	if got := texts(); !slices.Equal(got, []string{"first", "second, revised", "third"}) {
		t.Fatalf("after edit %q", got)
	}
	if err := a.MoveQueued(ctx, ref, third, first); err != nil {
		t.Fatal(err)
	}
	if err := a.MoveQueued(ctx, ref, third, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.MoveQueued(ctx, ref, first, second); err != nil {
		t.Fatalf("move to current position: %v", err)
	}
	if got := texts(); !slices.Equal(got, []string{"first", "second, revised", "third"}) {
		t.Fatalf("after moves %q", got)
	}
	if err := a.MoveQueued(ctx, ref, second, ""); err != nil {
		t.Fatal(err)
	}
	if got := texts(); !slices.Equal(got, []string{"first", "third", "second, revised"}) {
		t.Fatalf("after move to end %q", got)
	}
	if err := a.CancelQueued(ctx, ref, third); err != nil {
		t.Fatal(err)
	}
	var busy *execution.Busy
	if err := a.MoveQueued(ctx, ref, second, third); !errors.As(err, &busy) {
		t.Fatalf("move before cancelled = %v", err)
	}
	if err := a.EditQueued(ctx, ref, third, "x"); !errors.Is(err, execution.ErrNotFound) {
		t.Fatalf("edit cancelled = %v", err)
	}
	if err := a.MoveQueued(ctx, ref, third, ""); !errors.Is(err, execution.ErrNotFound) {
		t.Fatalf("move cancelled = %v", err)
	}
	var invalid *execution.Invalid
	if err := a.EditQueued(ctx, ref, second, "  "); !errors.As(err, &invalid) {
		t.Fatalf("edit to empty = %v", err)
	}
}
