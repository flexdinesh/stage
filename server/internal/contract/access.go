package contract

import "time"

type AccessMode string

const (
	AccessPersonal AccessMode = "personal"
	AccessPending  AccessMode = "setup_pending"
	AccessClaimed  AccessMode = "claimed"
)

type AccountRole string

const (
	RoleAdmin  AccountRole = "admin"
	RoleMember AccountRole = "member"
)

type AccountStatus string

const (
	AccountActive   AccountStatus = "active"
	AccountDisabled AccountStatus = "disabled"
)

type SessionAudience string

const (
	SessionBrowser SessionAudience = "browser"
	SessionCLI     SessionAudience = "cli"
	SessionAgent   SessionAudience = "agent"
)

// User is a person who creates work. Sign-in identities (identities table)
// map to a user later; machine tokens are machine principals, never users.
type User struct {
	ID          int64     `json:"id"`
	DisplayName string    `json:"displayName"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Visibility of a tree, task, schedule or notification.
type Visibility string

const (
	VisibilityTeam    Visibility = "team"
	VisibilityPrivate Visibility = "private"
)

// WorkScopeFields are a task's, tree's or schedule's stored scope, read with
// the row (nil when unscoped). Visibility and OwnerID are additive response
// fields on Teams servers only: the API clears them on legacy servers.
type WorkScopeFields struct {
	TeamID     *int64      `json:"-"`
	Visibility *Visibility `json:"visibility,omitempty"`
	OwnerID    *int64      `json:"ownerId,omitempty"`
}

// ClearScope drops the scope fields (legacy responses).
func (f *WorkScopeFields) ClearScope() { *f = WorkScopeFields{} }
