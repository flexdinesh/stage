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
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func main() {
	// Bound even a detached probe if the test driver disappears.
	time.AfterFunc(time.Minute, func() { os.Exit(1) })
	if len(os.Args) != 2 || !confined() {
		os.Exit(1)
	}
	switch os.Args[1] {
	case "agent":
		agent()
	case "consume", "fail", "hang":
		consume()
		switch os.Args[1] {
		case "fail":
			os.Exit(9)
		case "hang":
			// A descendant with its own session must die with the container.
			child := exec.Command("/probe", "child")
			child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if child.Run() != nil {
				os.Exit(10)
			}
		}
	case "child":
		time.Sleep(time.Minute)
	default:
		os.Exit(2)
	}
}

// Check the actual process boundary before touching stdin. Go's own
// close-on-exec poll descriptors may already exist.
func confined() bool {
	env := os.Environ()
	slices.Sort(env)
	dir, err := os.Getwd()
	if err != nil || dir != "/" || os.Getuid() != 65534 || os.Getgid() != 65534 ||
		(os.Args[1] != "child" && os.Getpid() != 1) ||
		!slices.Equal(env, []string{"HOME=/", "HOSTNAME=proof", "PATH=/"}) {
		return false
	}
	var core unix.Rlimit
	if unix.Getrlimit(unix.RLIMIT_CORE, &core) != nil || core.Cur != 0 || core.Max != 0 ||
		unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0) != nil {
		return false
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return false
	}
	for _, fd := range fds {
		n, err := strconv.Atoi(fd.Name())
		if err != nil {
			return false
		}
		if n > 2 {
			flags, err := unix.FcntlInt(uintptr(n), unix.F_GETFD, 0)
			if err != unix.EBADF && (err != nil || flags&unix.FD_CLOEXEC == 0) {
				return false
			}
		}
	}
	for fd := range 3 {
		if _, err := unix.IoctlGetTermios(fd, unix.TCGETS); err != unix.ENOTTY {
			return false
		}
	}
	return true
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
	if unix.Access("/probe", unix.W_OK) == nil || os.WriteFile("/escape", nil, 0600) == nil ||
		os.WriteFile("/dev/shm/escape", nil, 0600) == nil {
		os.Exit(7)
	}
	// No packets are sent. Connecting a UDP socket requires a route.
	if c, err := net.DialTimeout("udp4", "192.0.2.1:9", time.Second); err == nil {
		c.Close()
		os.Exit(8)
	}
	if _, err := os.Stdout.Write(line); err != nil {
		os.Exit(11)
	}
	if _, err := os.Stderr.Write(line); err != nil {
		os.Exit(12)
	}
}
