package capability

import (
	"context"
	"strings"
)

// MachineID resolves command's --machine value: an id, else a label.
func (api *API) MachineID(ctx context.Context, command, v string) (int64, error) {
	v = strings.TrimSpace(v)
	if id, err := ParseID(v); err == nil {
		return id, nil
	}
	machines, err := api.Client.Machines(ctx)
	if err != nil {
		return 0, err
	}
	var found []int64
	for _, m := range machines {
		if strings.EqualFold(m.Label, v) {
			found = append(found, m.ID)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return 0, Usagef("%s: no machine %q (stage machine list)", command, v)
	}
	return 0, Usagef("%s: %d machines are labeled %q: pass its id", command, len(found), v)
}
