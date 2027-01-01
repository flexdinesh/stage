// A disposable agent and a noisy stdin consumer for the Docker proof.
// No access to Stage, host paths or credentials.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

func main() {
	if len(os.Args) != 2 || os.Getuid() == 0 {
		os.Exit(1)
	}
	switch os.Args[1] {
	case "agent":
		agent()
	case "consume":
		consume()
	default:
		os.Exit(2)
	}
}

// This process has only its own request/reply pipes. Exercise both paths.
func agent() {
	in := json.NewDecoder(os.Stdin)
	receive := func(state string) string {
		var r struct {
			Ref, State string
			Expires    time.Time
		}
		in.DisallowUnknownFields()
		if in.Decode(&r) != nil || r.State != state || r.Ref == "" || r.Expires.IsZero() {
			os.Exit(3)
		}
		return r.Ref
	}
	const cmd = `{"Executable":"/probe","Args":["consume"],"Dir":"/"}`
	fmt.Printf(`{"ID":"direct","Key":"example","Command":%s}`+"\n", cmd)
	receive("succeeded")
	fmt.Println(`{"ID":"deferred","Key":"example"}`)
	ref := receive("ready")
	fmt.Printf(`{"Ref":%q,"Command":%s}`+"\n", ref, cmd)
	if receive("succeeded") != ref {
		os.Exit(4)
	}
	fmt.Printf(`{"ID":"saved","Key":"example","Command":%s}`+"\n", cmd)
	receive("succeeded")
}

func consume() {
	line, err := io.ReadAll(io.LimitReader(os.Stdin, 4098))
	if err != nil || len(line) != 65 || line[64] != '\n' || !bytes.Equal(line[:32], line[32:64]) {
		os.Exit(5)
	}
	for _, v := range append(os.Args, os.Environ()...) {
		if strings.Contains(v, string(line[:32])) {
			os.Exit(6)
		}
	}
	if os.WriteFile("/escape", line, 0600) == nil {
		os.Exit(7)
	}
	// No packets are sent. Connecting a UDP socket requires a route.
	if c, err := net.DialTimeout("udp4", "192.0.2.1:9", time.Second); err == nil {
		c.Close()
		os.Exit(8)
	}
	os.Stdout.Write(line)
	os.Stderr.Write(line)
}
