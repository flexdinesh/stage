package worker

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

// HostMachineID is the OS machine id: /etc/machine-id on Linux (else
// /var/lib/dbus/machine-id), IOPlatformUUID on macOS; "" when unavailable.
func HostMachineID() string { return hostMachineID() }
