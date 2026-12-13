package worker

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Fingerprint is this worker's host fingerprint (ADR 0032): an HMAC-SHA256
// keyed by the OS machine id hostID over the Stage identity and the worker
// directory, so the raw machine id never leaves the host. The same host,
// identity and directory give the same value across leave and join; the main
// server uses it to give a rejoining machine its id back. "" when the host
// has no machine id (most containers).
func Fingerprint(hostID, identity, dir string) string {
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(hostID))
	_, _ = mac.Write([]byte("stage machine fingerprint v1\x00" + identity + "\x00" + dir))
	return hex.EncodeToString(mac.Sum(nil))
}

// IDFingerprint is the fingerprint of a worker identity the user passes
// (`stage worker join --id`, STAGE_WORKER_ID; ADR 0034): an HMAC-SHA256
// keyed by id over the Stage identity, without the worker directory, so the
// id alone names the machine (a container without a volume rejoins as the
// same machine). "" when id is blank.
func IDFingerprint(id, identity string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(id))
	_, _ = mac.Write([]byte("stage machine id fingerprint v1\x00" + identity))
	return hex.EncodeToString(mac.Sum(nil))
}

// HostIDFile is the worker dir file that holds a random host id when the
// host has no OS machine id (ADR 0034). Leave keeps it, so a worker whose
// dir persists (a container volume) rejoins as the same machine.
const HostIDFile = "host-id"

// hostIDFromFile reads dir's host id, creating one (32 random bytes, hex,
// 0600) when there is none.
func hostIDFromFile(dir string) (string, error) {
	path := filepath.Join(dir, HostIDFile)
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("host id: %w", err)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("host id: %w", err)
	}
	return id, nil
}

// joinFingerprint is the fingerprint a join sends, from the first identity
// available (ADR 0034): the id the user passes, the OS machine id, else the
// worker dir's host id file.
func joinFingerprint(id, osID, identity, dir string) (string, error) {
	if fp := IDFingerprint(id, identity); fp != "" {
		return fp, nil
	}
	if fp := Fingerprint(osID, identity, dir); fp != "" {
		return fp, nil
	}
	hostID, err := hostIDFromFile(dir)
	if err != nil {
		return "", err
	}
	return Fingerprint(hostID, identity, dir), nil
}

// HostMachineID is the OS machine id: /etc/machine-id on Linux (else
// /var/lib/dbus/machine-id), IOPlatformUUID on macOS; "" when unavailable.
func HostMachineID() string { return hostMachineID() }
