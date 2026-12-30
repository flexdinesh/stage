package api_test

import (
	"fmt"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
)

func TestNotes(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/app")
	var n contract.Note
	e.must("POST", "/api/notes", map[string]any{"title": "Ship", "projectId": p.ID, "body": "- [ ] a\n- [ ] b"}, 201, &n)
	path := fmt.Sprintf("/api/notes/%d", n.ID)
	read := n.Revision
	e.must("POST", path+"/tick", map[string]any{"items": []int{1}, "done": true}, 200, &n)
	if n.Body != "- [x] a\n- [ ] b" || n.Unticked != 1 {
		t.Fatalf("ticked %+v", n)
	}
	// Text read before the tick is refused, with the current revision it is saved.
	var conflict struct {
		Code string `json:"code"`
	}
	e.must("PATCH", path, map[string]any{"body": "new", "revision": read}, 409, &conflict)
	if conflict.Code != "note_changed" {
		t.Fatalf("conflict %+v", conflict)
	}
	e.must("PATCH", path, map[string]any{"body": "- [ ] c", "revision": n.Revision}, 200, &n)

	var list struct {
		Notes []contract.Note `json:"notes"`
	}
	e.must("GET", fmt.Sprintf("/api/notes?project=%d&unticked=true&q=C", p.ID), nil, 200, &list)
	if len(list.Notes) != 1 || len(list.Notes[0].Items) != 1 || list.Notes[0].Body != "" {
		t.Fatalf("list %+v", list)
	}
	e.must("PATCH", path, map[string]any{"archived": true}, 200, &n)
	// Open is the default list.
	e.must("GET", "/api/notes", nil, 200, &list)
	if list.Notes == nil || len(list.Notes) != 0 {
		t.Fatalf("open list %+v", list)
	}

	e.must("POST", "/api/notes", map[string]any{"title": ""}, 400, nil)
	e.must("POST", "/api/notes", map[string]any{"title": "x", "taskId": 999999}, 400, nil)
	for _, q := range []string{"status=later", "task=x", "unticked=maybe"} {
		e.must("GET", "/api/notes?"+q, nil, 400, nil)
	}
	e.must("PATCH", path, map[string]any{"due": "tomorrow"}, 400, nil)
	e.must("POST", path+"/tick", map[string]any{"items": []int{9}, "done": true}, 400, nil)
	e.must("DELETE", path, nil, 204, nil)
	e.must("GET", path, nil, 404, nil)
}

// A link copied when notes were goals opens the note with its id.
func TestResolveNoteRef(t *testing.T) {
	e := newEnv(t)
	var n contract.Note
	e.must("POST", "/api/notes", map[string]any{"title": "Ship"}, 201, &n)
	for _, kind := range []string{"notes", "goals"} {
		got := e.resolve(fmt.Sprintf("[Ship](http://localhost:7380/%s/%d)", kind, n.ID), 200)
		if got.Kind != "note" || !isID(got.NoteID, n.ID) || got.TaskID != nil {
			t.Fatalf("%s ref %+v", kind, got)
		}
	}
	e.resolve("http://localhost:7380/notes/9999", 404)
}
