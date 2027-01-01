// Package authenticator produces disposable evidence for the isolation tests.
package authenticator

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

func encode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func Keys(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, ed25519.PrivateKey, []byte) {
	t.Helper()
	root, issuer, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cose, err := webauthncbor.Marshal(map[int]any{1: 1, 3: -8, -1: 6, -2: []byte(pub)})
	if err != nil {
		t.Fatal(err)
	}
	return root, issuer, key, cose
}

func Sign(t *testing.T, issuer ed25519.PrivateKey, record any) []byte {
	t.Helper()
	sig, err := issuer.Sign(rand.Reader, encode(t, record), &ed25519.Options{Context: "stage/vault/owner-enrollment/v1"})
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

func Assertion(t *testing.T, key ed25519.PrivateKey, id, handle []byte, rpID string, challenge protocol.CollectedClientData, flags byte, count uint32) []byte {
	t.Helper()
	client := encode(t, challenge)
	rp, digest := sha256.Sum256([]byte(rpID)), sha256.Sum256(client)
	data := binary.BigEndian.AppendUint32(append(rp[:], flags), count)
	sig := ed25519.Sign(key, append(data, digest[:]...))
	b64 := base64.RawURLEncoding.EncodeToString
	return encode(t, map[string]any{
		"type": "public-key", "id": b64(id), "rawId": b64(id),
		"response": map[string]string{"clientDataJSON": b64(client), "authenticatorData": b64(data),
			"signature": b64(sig), "userHandle": b64(handle)},
	})
}
