package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
)

// Secret is released only by an explicit call to Reveal. Formatting and
// ordinary serialization do not include its value.
type Secret struct{ value string }

func (s Secret) Reveal() string { return s.value }

func (Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[redacted]")) }

func newSecret() (Secret, store.TokenDigest) {
	var raw [32]byte
	rand.Read(raw[:])
	return Secret{base64.RawURLEncoding.EncodeToString(raw[:])}, sha256.Sum256(raw[:])
}

func tokenDigest(token string) (store.TokenDigest, bool) {
	var raw [32]byte
	if len(token) != base64.RawURLEncoding.EncodedLen(len(raw)) {
		return store.TokenDigest{}, false
	}
	n, err := base64.RawURLEncoding.Strict().Decode(raw[:], []byte(token))
	if err != nil || n != len(raw) {
		return store.TokenDigest{}, false
	}
	return sha256.Sum256(raw[:]), true
}

// Link holds the once-returned grant URL and the deadline shown with it.
type Link struct {
	address   Secret
	ExpiresAt time.Time
}

func (l Link) URL() string { return l.address.Reveal() }

func (Link) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte("[redacted link]")) }

func grantPath(purpose store.GrantPurpose) string {
	switch purpose {
	case store.GrantSetup:
		return "/auth/setup"
	case store.GrantInvite:
		return "/auth/invite"
	case store.GrantPasswordReset:
		return "/auth/reset"
	}
	return ""
}

// ParsePublicOrigin validates the origin and exposes a public account error.
func ParsePublicOrigin(raw string) (string, error) {
	origin, err := contract.ParsePublicOrigin(raw)
	if err != nil {
		return "", ErrPublicOrigin
	}
	return origin, nil
}
