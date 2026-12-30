package api_test

import (
	"encoding/json"
	"net/url"
	"slices"
	"testing"
)

type listPage struct {
	Tasks      []closeTask `json:"tasks"`
	Trees      []closeTree `json:"trees"`
	NextCursor *string     `json:"nextCursor"`
	Total      *int        `json:"total"`
}

func TestListPaging(t *testing.T) {
	e := newEnv(t)
	p := e.project("/w/pages")
	var made []int64
	for _, title := range []string{"a", "b", "c", "d", "e"} {
		made = append(made, e.task(p.ID, title, nil).ID)
	}
	root := e.task(p.ID, "root", nil)
	member := e.task(p.ID, "member", map[string]any{"needs": []int64{root.ID}})

	// Unpaged: no cursor or total.
	var whole map[string]json.RawMessage
	e.must("GET", "/api/tasks", nil, 200, &whole)
	if _, ok := whole["total"]; ok {
		t.Fatalf("unpaged list has a total: %s", whole["total"])
	}
	if _, ok := whole["nextCursor"]; ok {
		t.Fatal("unpaged list has a cursor")
	}

	// Paged walk, newest first, outside trees.
	var got []int64
	cursor := ""
	for range 10 {
		var page listPage
		e.must("GET", "/api/tasks?tree=none&limit=2"+cursor, nil, 200, &page)
		if page.Total == nil || *page.Total != len(made) {
			t.Fatalf("total %v, want %d", page.Total, len(made))
		}
		for _, x := range page.Tasks {
			got = append(got, x.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = "&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	want := slices.Clone(made)
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Fatalf("walked %v, want %v", got, want)
	}

	if ids := e.closeTasks("?tree=none"); slices.Contains(ids, root.ID) || slices.Contains(ids, member.ID) {
		t.Fatalf("tree=none lists tree members %v", ids)
	}
	if ids := e.closeTasks("?completed=false"); len(ids) != len(made)+2 {
		t.Fatalf("uncompleted %v", ids)
	}
	if ids := e.closeTasks("?completed=true"); len(ids) != 0 {
		t.Fatalf("completed %v", ids)
	}

	var trees listPage
	e.must("GET", "/api/trees?status=all&limit=1", nil, 200, &trees)
	if len(trees.Trees) != 1 || trees.Total == nil || *trees.Total != 1 || trees.NextCursor != nil {
		t.Fatalf("tree page %+v", trees)
	}
	if ids := e.closeTrees("?status=closed"); len(ids) != 0 {
		t.Fatalf("closed trees %v", ids)
	}
	if ids := e.closeTrees("?status=completed"); len(ids) != 0 {
		t.Fatalf("completed trees %v", ids)
	}

	for _, bad := range []string{
		"/api/tasks?limit=0",
		"/api/tasks?limit=201",
		"/api/tasks?limit=x",
		"/api/tasks?cursor=abc",
		"/api/tasks?limit=2&cursor=abc",
		"/api/tasks?tree=some",
		"/api/tasks?completed=maybe",
		"/api/tasks?completedBefore=yesterday",
		"/api/tasks?sort=title&limit=2",
		"/api/tasks?sort=completed&limit=2",
		"/api/tasks?sort=completed&completed=true",
		"/api/trees?limit=0",
		"/api/trees?status=completed&sort=completed",
		"/api/trees?limit=1&cursor=abc",
	} {
		e.must("GET", bad, nil, 400, nil)
	}
	e.must("GET", "/api/tasks?completed=true&sort=completed&limit=2", nil, 200, nil)
	e.must("GET", "/api/tasks?finished=true&sort=completed&limit=2", nil, 200, nil)
	e.must("GET", "/api/trees?status=completed&sort=completed&limit=2&completedBefore=2026-01-01", nil, 200, nil)
}
