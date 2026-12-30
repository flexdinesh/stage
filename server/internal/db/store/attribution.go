package store

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"

	"github.com/flexdinesh/stage/server/internal/contract"
)

type (
	Actor       = contract.Actor
	Cause       = contract.Cause
	Attribution = contract.Attribution
)

// AttributionColumn encodes attribution as a storage column. The public wire type stays driver-free.
type AttributionColumn Attribution

func (a AttributionColumn) Value() (driver.Value, error) {
	a.Actor.DisplayName = ""
	if a.Actor.Kind == "" {
		a.Actor.Kind = "unknown"
	}
	b, err := json.Marshal(a)
	return string(b), err
}

func (a *AttributionColumn) Scan(value any) error {
	if value == nil {
		*a = AttributionColumn{Actor: Actor{Kind: "historical"}}
		return nil
	}
	var b []byte
	switch v := value.(type) {
	case string:
		b = []byte(v)
	case []byte:
		b = v
	default:
		return fmt.Errorf("scan attribution: unexpected %T", value)
	}
	return json.Unmarshal(b, a)
}
