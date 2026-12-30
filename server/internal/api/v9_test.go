package api_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPushObservationsKeepsStrictBoundedDecoding(t *testing.T) {
	e := newEnv(t)
	path := "/api/connections/1/observations"
	for _, tc := range []struct {
		name, body, error string
	}{
		{"malformed", `{"observations":[`, "invalid JSON body: unexpected EOF"},
		{"unknown nested field", `{"observations":[{"links":{"unknown":true}}]}`, `invalid JSON body: json: unknown field "unknown"`},
		{"trailing object", `{"observations":[]} {}`, "body must contain one JSON object"},
		{"body limit", `{"observations":[]}` + strings.Repeat(" ", 1<<20), "body exceeds 1048576 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(tc.body)))
			var out errOut
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 400 || out.Error != tc.error {
				t.Fatalf("status %d, body %q, want 400 with %q", rec.Code, rec.Body, tc.error)
			}
		})
	}
}
