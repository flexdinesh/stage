// Package testport picks loopback TCP ports for tests that must name a
// port before a server binds it (listen addresses reject port 0).
package testport

import (
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
)

// floor is the lowest port Free picks: above well-known and common dev
// ports.
const floor = 10000

// Free returns "127.0.0.1:PORT" for a port free now and below the kernel's
// ephemeral range, so no other process's port-0 bind or outgoing connection
// can take it before the caller binds it. Only another caller picking the
// same random port can, which is unlikely across the range.
func Free(t testing.TB) string {
	t.Helper()
	top := EphemeralLow()
	for range 200 {
		port := floor + rand.IntN(top-floor)
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		addr := l.Addr().String()
		_ = l.Close()
		return addr
	}
	t.Fatalf("testport: no free port in [%d, %d)", floor, top)
	return ""
}

// EphemeralLow is the first port of the kernel's ephemeral range: Linux
// ip_local_port_range, else the IANA default 49152 (macOS and BSDs).
func EphemeralLow() int {
	if b, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range"); err == nil {
		if f := strings.Fields(string(b)); len(f) == 2 {
			if n, err := strconv.Atoi(f[0]); err == nil && n > floor+1000 {
				return n
			}
		}
	}
	return 49152
}
