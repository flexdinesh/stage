package secret_test

import (
	"bytes"
	stdjson "encoding/json"
	json "encoding/json/v2"
	"errors"
	"io"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/capabilities"
	"github.com/flexdinesh/stage/server/internal/capabilities/secret"
)

// secretFields are the exact fields of each secret tool, by the path of the
// object they belong to.
var secretFields = map[string]map[string][]string{
	"secret_request": {
		"":              {"taskId", "attempt", "callerSession", "requestId", "key", "purpose", "command"},
		"callerSession": {"connectionId", "externalSessionId"},
		"command":       {"executable", "args", "dir"},
	},
	"secret_run": {
		"":              {"taskId", "attempt", "callerSession", "ref", "command"},
		"callerSession": {"connectionId", "externalSessionId"},
		"command":       {"executable", "args", "dir"},
	},
	"secret_status": {
		"":              {"taskId", "attempt", "callerSession", "ref", "waitSeconds"},
		"callerSession": {"connectionId", "externalSessionId"},
	},
}

// Arguments of a secret tool, called by its name or its old one, are read one
// way only: an accepted value is one
// object of at most 64 KiB with exact field names, none repeated and no
// null, and what it decodes to is accepted again.
func FuzzSecretArguments(f *testing.F) {
	tools := []string{"secret_request", "secret_run", "secret_status", "request_secret", "run_with_secret", "get_secret_request"}
	inputs := map[string]func() any{
		"secret_request": func() any { return new(secret.RequestArgs) },
		"secret_run":     func() any { return new(secret.RunArgs) },
		"secret_status":  func() any { return new(secret.StatusArgs) },
	}
	for i, s := range []string{
		`{"taskId":7,"attempt":1,"callerSession":{"connectionId":3,"externalSessionId":"s1"},"requestId":"64b5877f-ee17-41e6-bb34-5d94b7d27778","key":"example","purpose":"Check the account","command":{"executable":"/opt/consume","args":["check"],"dir":"/home/user"}}`,
		`{"taskId":7,"attempt":1,"ref":"r1","command":{"executable":"/opt/consume","args":[],"dir":"/"}}`,
		`{"taskId":7,"attempt":1,"ref":"r1","waitSeconds":25}`,
		`{"taskId":7,"attempt":1,"key":"example","\u006bey":"other"}`,
		`{"taskId":7,"attempt":1,"ref":"r1","command":{"executable":"/opt/consume","args":["a",null],"dir":"/"}}`,
		`{"taskId":7,"Attempt":1,"ref":"r1"}`,
		`{"taskId":7,"attempt":1}{"taskId":8}`,
		`{"taskId":7,"attempt":1,"value":"hunter22"}`,
		`null`,
		`{"requestId":"64b5877f-ee17-41e6-bb34-5d94b7d27778","key":"example","purpose":"Check the account"}`,
		`{"ref":"r1","command":{"executable":"/opt/consume","args":[],"dir":"/"}}`,
		`{"ref":"r1","attempt":1,"taskId":null}`,
	} {
		f.Add(uint8(i), []byte(s))
	}
	f.Fuzz(func(t *testing.T, which uint8, data []byte) {
		called := tools[int(which)%len(tools)]
		tool, args, err := capabilities.ToolCall(called, data)
		if err != nil {
			return
		}
		input := inputs[tool]()
		if !bytes.Equal(args, data) || json.Unmarshal(args, input) != nil {
			t.Fatalf("accepted %q as %q", data, args)
		}
		if len(data) > 64<<10 || !utf8.Valid(data) {
			t.Fatalf("accepted %d bytes, UTF-8 %v", len(data), utf8.Valid(data))
		}
		dec := stdjson.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if open, err := dec.Token(); err != nil || open != stdjson.Delim('{') {
			t.Fatalf("accepted %q, want an object (%v)", data, err)
		}
		exactObject(t, dec, secretFields[tool], "")
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			t.Fatalf("accepted %q with a trailing value", data)
		}
		again, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := capabilities.ToolCall(called, again); len(again) <= 64<<10 && err != nil {
			t.Fatalf("accepted %q but not what it means, %s", data, again)
		}
	})
}

// exactObject reads the rest of an object whose { was read.
func exactObject(t *testing.T, dec *stdjson.Decoder, fields map[string][]string, path string) {
	t.Helper()
	var seen []string
	for dec.More() {
		token, err := dec.Token()
		name, ok := token.(string)
		if err != nil || !ok || !slices.Contains(fields[path], name) || slices.Contains(seen, name) {
			t.Fatalf("accepted the unknown or repeated field %q in %q (%v)", token, path, err)
		}
		seen = append(seen, name)
		exactValue(t, dec, fields, name)
	}
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
}

func exactValue(t *testing.T, dec *stdjson.Decoder, fields map[string][]string, name string) {
	t.Helper()
	token, err := dec.Token()
	if err != nil || token == nil {
		t.Fatalf("accepted null or nothing for %q (%v)", name, err)
	}
	switch token {
	case stdjson.Delim('{'):
		exactObject(t, dec, fields, name)
	case stdjson.Delim('['):
		for dec.More() {
			exactValue(t, dec, fields, name)
		}
		if _, err := dec.Token(); err != nil {
			t.Fatal(err)
		}
	}
}
