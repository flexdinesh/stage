package capability

import (
	"fmt"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Input values several capabilities take.

// ParseRunBy parses stage | agent ("" = omitted).
func ParseRunBy(s string) (*contract.RunBy, error) {
	v := contract.RunBy(strings.TrimSpace(s))
	if v == "" {
		return nil, nil
	}
	if !v.Valid() {
		return nil, fmt.Errorf("invalid runBy %q (want stage|agent)", s)
	}
	return &v, nil
}

// ParseTime parses an ISO date (midnight UTC) or RFC 3339 datetime
// (no zone = UTC), as the REST list filters do; "" = nil.
func ParseTime(name, v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return &t, nil
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("invalid %s %q (want ISO date or datetime)", name, v)
}
