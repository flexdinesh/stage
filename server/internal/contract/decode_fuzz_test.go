package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// strictBody has the shapes of a request body. Fields inside an
// Optional[struct] are not covered: Optional decodes its value itself and
// does not refuse unknown ones.
type strictBody struct {
	Title         string          `json:"title"`
	ProjectID     Optional[int64] `json:"projectId"`
	CallerSession *SessionRef     `json:"callerSession"`
	Links         []ReportLink    `json:"links"`
}

// What DecodeStrict accepts is one JSON object (or null, or nothing) with
// known fields only, nested ones included. Everything else is a 400.
func FuzzDecodeStrict(f *testing.F) {
	for _, s := range []string{
		``,
		" \n",
		`null`,
		`{"title":"Fix the build","projectId":null,"callerSession":{"connectionId":3,"externalSessionId":"s1"}}`,
		`{"Title":"acme/app","links":[{"label":"CI","url":"https://ci.example/1"},null]}`,
		`{"title":"a","tite":"b"}`,
		`{"callerSession":{"connectionId":3,"session":"s1"}}`,
		`{"links":[{"label":"CI","href":"https://ci.example/1"}]}`,
		`{"title":"a"}{"title":"b"}`,
		`{"title":"a"} ]`,
		`[{"title":"a"}]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var body strictBody
		if err := DecodeStrict(raw, &body); err != nil {
			if _, ok := errors.AsType[*InvalidError](err); !ok {
				t.Fatalf("%q: %T, want an InvalidError", raw, err)
			}
			return
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			return
		}
		var got any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatalf("accepted %q, which is not one JSON value: %v", raw, err)
		}
		if got == nil {
			return
		}
		top := known(t, got, "title", "projectId", "callerSession", "links")
		for name, v := range top {
			switch {
			case v == nil:
			case strings.EqualFold(name, "callerSession"):
				known(t, v, "connectionId", "externalSessionId")
			case strings.EqualFold(name, "links"):
				links, ok := v.([]any)
				if !ok {
					t.Fatalf("accepted %q as links", v)
				}
				for _, l := range links {
					if l != nil {
						known(t, l, "label", "url")
					}
				}
			}
		}
	})
}

func known(t *testing.T, v any, names ...string) map[string]any {
	t.Helper()
	object, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("accepted %v, want an object", v)
	}
next:
	for name := range object {
		for _, n := range names {
			if strings.EqualFold(name, n) {
				continue next
			}
		}
		t.Fatalf("accepted the unknown field %q", name)
	}
	return object
}
