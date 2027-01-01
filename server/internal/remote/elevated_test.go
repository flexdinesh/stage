//go:build unix

package remote_test

import (
	"errors"
	"testing"

	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/remote/remotetest"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// A command on a joined machine: its output, its question and the sealed
// answer cross the worker's channel.
func TestElevatedOverChannel(t *testing.T) {
	rig := remotetest.New(t, 2, nil)
	h := remote.Elevated{Hub: rig.Hub(), Machine: 2}
	var re *workerchan.RemoteError
	if _, err := h.Support(t.Context()); !errors.As(err, &re) || re.Code != workerchan.CodeOperationUnavailable {
		t.Fatalf("a worker that runs no commands: %v", err)
	}
	rig.StopWorker()
	rig.SetElevated(&elevate.Runner{})
	rig.StartWorker()
	o, err := h.Open(t.Context(), elevate.Command{ID: "run", Argv: []string{"sh", "-c", `printf 'Sure? [y/N] '; read -r a; echo "said $a"`}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	send := func(seq int, line string) {
		t.Helper()
		in, err := elevate.Seal(o.Key, "run", seq, false, []byte(line))
		if err == nil {
			err = h.Send(t.Context(), in)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	out, q := "", elevate.Query{ID: "run", WaitMS: 10000, Revision: -1}
	until := func(want elevate.State) {
		t.Helper()
		for {
			st, err := h.Status(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			out, q.Cursor, q.Revision = out+st.Output, st.Cursor, st.Revision
			if st.State == want {
				return
			}
			if st.State.Done() {
				t.Fatalf("%s, want %s: %q", st.State, want, out)
			}
		}
	}
	send(0, "")
	until(elevate.Asking)
	send(1, "y")
	until(elevate.Ended)
	if out != "Sure? [y/N] y\nsaid y\n" {
		t.Fatalf("printed %q", out)
	}
}
