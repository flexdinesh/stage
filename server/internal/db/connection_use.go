package db

import (
	"context"
	"slices"
)

// Connection use on Teams v1 servers (docs/storage.md "Team catalog", #895).
// The API binds a request to an evaluator that decides, inside each
// transaction that reads or changes catalog data, which of the team's
// connections the caller may use (owner, machine grant or connection
// grant, ADR 0033). Without one (legacy servers, personal mode, background
// work) every connection is usable and nothing is filtered.

// ConnectionUse evaluates the caller's usable connections in tx. It reads
// current memberships, registrations and grants, so a cached answer is
// never authority.
type ConnectionUse func(ctx context.Context, tx ResourceTx) (Usable, error)

// Usable is a set of connections the caller may use.
type Usable struct {
	all bool
	ids map[int64]bool
}

// AllConnections is unrestricted use.
func AllConnections() Usable { return Usable{all: true} }

// UsableConnections is use of exactly ids.
func UsableConnections(ids ...int64) Usable {
	u := Usable{ids: make(map[int64]bool, len(ids))}
	for _, id := range ids {
		u.ids[id] = true
	}
	return u
}

// Has reports whether connection is usable.
func (u Usable) Has(connection int64) bool { return u.all || u.ids[connection] }

// Restricted reports whether u filters anything.
func (u Usable) Restricted() bool { return !u.all }

// IDs lists a restricted set's connections in order (nil when unrestricted).
func (u Usable) IDs() []int64 {
	if u.all {
		return nil
	}
	out := make([]int64, 0, len(u.ids))
	for id := range u.ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

type connectionUseKey struct{}

// WithConnectionUse binds ctx to the caller's connection use evaluator. Only
// the API calls it, for a Teams v1 request whose access is enforced.
func WithConnectionUse(ctx context.Context, use ConnectionUse) context.Context {
	return context.WithValue(ctx, connectionUseKey{}, use)
}

// usableConnections evaluates ctx's connection use in tx (unrestricted when
// none is bound).
func usableConnections(ctx context.Context, tx ResourceTx) (Usable, error) {
	use, ok := ctx.Value(connectionUseKey{}).(ConnectionUse)
	if !ok || use == nil {
		return AllConnections(), nil
	}
	return use(ctx, tx)
}
