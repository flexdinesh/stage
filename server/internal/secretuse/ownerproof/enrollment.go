// Package ownerproof verifies a single reviewed vault decision (ADR 0046).
// There is no product enrollment source or agent-facing transport.
package ownerproof

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol/webauthncose"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// ErrDenied is the only public failure. Never forward WebAuthn diagnostics.
var ErrDenied = errors.New("owner verification unavailable")

// Pin is trusted deployment state. Generation must advance on recovery.
// Neither this nor the signing authority comes from the enrollment delivery.
type Pin struct {
	Installation, Origin string
	TeamID, AccountID    int64
	Generation           uint64
}

// Enrollment is the independent registrar's record of a verified,
// single-device WebAuthn registration. PublicKey is the COSE key.
type Enrollment struct {
	Pin                                 Pin
	UserHandle, CredentialID, PublicKey []byte
	SignCount                           uint32
}

const enrollmentDomain = "stage/vault/owner-enrollment/v1"

// New verifies an externally provisioned enrollment. Keep one verifier per
// active pin, revoke it before rotation, and never resurrect an old generation.
func New(authority ed25519.PublicKey, pin Pin, record Enrollment, signature []byte) (Verifier, error) {
	origin, err := contract.ParsePublicOrigin(pin.Origin)
	if err != nil || origin != pin.Origin || pin != record.Pin ||
		pin.Installation == "" || !utf8.ValidString(pin.Installation) ||
		pin.TeamID <= 0 || pin.AccountID <= 0 || pin.Generation == 0 ||
		len(authority) != ed25519.PublicKeySize || len(record.UserHandle) < 16 || len(record.UserHandle) > 64 ||
		len(record.CredentialID) == 0 || len(record.CredentialID) > 1023 ||
		len(record.PublicKey) == 0 || len(record.PublicKey) > 4096 {
		return nil, ErrDenied
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || !strings.Contains(u.Hostname(), ".") ||
		net.ParseIP(u.Hostname()) != nil || strings.HasSuffix(u.Hostname(), ".localhost") {
		return nil, ErrDenied
	}
	message, err := json.Marshal(record)
	if err != nil || ed25519.VerifyWithOptions(authority, message, signature, &ed25519.Options{Context: enrollmentDomain}) != nil {
		return nil, ErrDenied
	}
	if _, err := webauthncose.ParsePublicKey(record.PublicKey); err != nil {
		return nil, ErrDenied
	}
	rp, err := webauthn.New(&webauthn.Config{
		RPDisplayName: "Stage", RPID: u.Hostname(), RPOrigins: []string{origin},
	})
	if err != nil {
		return nil, ErrDenied
	}
	return &verifier{
		pin: pin, rp: rp, decisions: make(map[string]decision),
		user: owner{handle: slices.Clone(record.UserHandle), credential: webauthn.Credential{
			ID: slices.Clone(record.CredentialID), PublicKey: slices.Clone(record.PublicKey),
			Authenticator: webauthn.Authenticator{SignCount: record.SignCount},
		}},
	}, nil
}

type owner struct {
	handle     []byte
	credential webauthn.Credential
}

func (o owner) WebAuthnID() []byte        { return o.handle }
func (owner) WebAuthnName() string        { return "owner" }
func (owner) WebAuthnDisplayName() string { return "Owner" }
func (o owner) WebAuthnCredentials() []webauthn.Credential {
	return []webauthn.Credential{o.credential}
}
