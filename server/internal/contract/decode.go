package contract

import (
	"bytes"
	"encoding/json"
	"io"
)

// DecodeStrict decodes one JSON object (empty: {}) into v, rejecting unknown
// fields; errors are Invalid.
func DecodeStrict(raw []byte, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return Invalid("invalid JSON body: %v", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return Invalid("body must contain one JSON object")
	}
	return nil
}
