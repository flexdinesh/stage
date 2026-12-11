package testport

import (
	"net"
	"strconv"
	"testing"
)

func TestFreeIsBindableAndBelowEphemeralRange(t *testing.T) {
	top := EphemeralLow()
	for range 20 {
		addr := Free(t)
		host, p, err := net.SplitHostPort(addr)
		if err != nil || host != "127.0.0.1" {
			t.Fatalf("Free() = %q", addr)
		}
		port, err := strconv.Atoi(p)
		if err != nil || port < floor || port >= top {
			t.Fatalf("port %s outside [%d, %d)", p, floor, top)
		}
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatalf("bind %s: %v", addr, err)
		}
		_ = l.Close()
	}
}
