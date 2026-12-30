package notify

import (
	"sync"
	"time"
)

// PresenceTTL is how long a client's "active" report lasts without a
// heartbeat (clients beat every 20s while visible and focused).
const PresenceTTL = 45 * time.Second

// Presence tracks which clients of each account are in active use (visible
// and focused) right now (docs/api.md "Presence"). Memory only: a restart
// forgets it, and the next heartbeat restores it.
type Presence struct {
	mu      sync.Mutex
	now     func() time.Time
	clients map[int64]map[string]presenceEntry // user → client → entry
}

type presenceEntry struct {
	endpoint string // the client's push endpoint; "" when it has none
	seen     time.Time
}

// NewPresence returns an empty tracker.
func NewPresence() *Presence {
	return &Presence{now: time.Now, clients: map[int64]map[string]presenceEntry{}}
}

// Report records client of user as active (seen now) or not active.
// endpoint ties the client to its push subscription, if any.
func (p *Presence) Report(user int64, client, endpoint string, active bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !active {
		delete(p.clients[user], client)
		if len(p.clients[user]) == 0 {
			delete(p.clients, user)
		}
		return
	}
	if p.clients[user] == nil {
		p.clients[user] = map[string]presenceEntry{}
	}
	p.clients[user][client] = presenceEntry{endpoint: endpoint, seen: p.now()}
}

// Active reports whether any client of user is active, and the push
// endpoints of the active ones. Expired entries are dropped.
func (p *Presence) Active(user int64) (bool, map[string]bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	endpoints := map[string]bool{}
	for client, e := range p.clients[user] {
		if now.Sub(e.seen) > PresenceTTL {
			delete(p.clients[user], client)
			continue
		}
		if e.endpoint != "" {
			endpoints[e.endpoint] = true
		}
	}
	if len(p.clients[user]) == 0 {
		delete(p.clients, user)
		return false, endpoints
	}
	return true, endpoints
}
