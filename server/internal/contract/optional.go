package contract

import (
	"bytes"
	"encoding/json"
)

// Optional is a PATCH field: Set when present in JSON, Null when JSON null.
type Optional[T any] struct {
	Set  bool
	Null bool
	V    T
}

// UnmarshalJSON rejects unknown fields inside V: a caller's strict decoder does
// not reach into a custom unmarshaler.
func (o *Optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		var zero T
		o.V = zero
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(&o.V)
}

// Ptr returns a pointer to V, or nil when unset or null.
func (o Optional[T]) Ptr() *T {
	if !o.Set || o.Null {
		return nil
	}
	v := o.V
	return &v
}
