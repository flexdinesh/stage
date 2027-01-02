//go:build unix

package elevate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeSudo asks like sudo does and runs the command when the password is
// "correct horse". -v and -k are recorded beside it.
const fakeSudo = `#!/bin/sh
case "$1" in
-n|-v) echo "sudo $*" >>"$(dirname "$0")/renewed"; exit 0;;
esac
[ "$1" = -k ] || exit 9
[ $# -gt 1 ] || { echo dropped >>"$(dirname "$0")/renewed"; exit 0; }
prompt=$3; shift 4
for try in 1 2 3; do
  stty -echo; printf '%s' "$prompt"; read -r p; stty echo; echo
  [ "$p" = "correct horse" ] && exec "$@"
  echo "Sorry, try again."
done
echo "sudo: 3 incorrect password attempts"; exit 1
`

type rig struct {
	t *testing.T
	r *Runner
	// key and seq of the one run.
	key []byte
	seq int
	out string
	q   Query
}

func newRig(t *testing.T) *rig {
	sudo := filepath.Join(t.TempDir(), "sudo")
	if err := os.WriteFile(sudo, []byte(fakeSudo), 0o755); err != nil {
		t.Fatal(err)
	}
	return &rig{t: t, r: &Runner{Sudo: sudo}, q: Query{ID: "run", WaitMS: 5000, Revision: -1}}
}

func (g *rig) open(root bool, argv ...string) {
	g.t.Helper()
	o, err := g.r.Open(g.t.Context(), Command{ID: "run", Argv: argv, Root: root, Dir: g.t.TempDir()})
	if err != nil {
		g.t.Fatal(err)
	}
	g.key = o.Key
	g.t.Cleanup(func() {
		_ = g.r.Stop(context.Background(), "run")
		for i := 0; i < 100 && g.r.Busy(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
	})
}

func (g *rig) send(line string, hidden bool) {
	g.t.Helper()
	in, err := Seal(g.key, "run", g.seq, hidden, []byte(line))
	if err == nil {
		err = g.r.Send(g.t.Context(), in)
	}
	if err != nil {
		g.t.Fatal(err)
	}
	g.seq++
}

// until follows the run to state.
func (g *rig) until(state State) Status {
	g.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		st, err := g.r.Status(g.t.Context(), g.q)
		if err != nil {
			g.t.Fatal(err)
		}
		if strings.Contains(st.Line, "STAGE-") {
			g.t.Fatalf("shows sudo's own question %q", st.Line)
		}
		g.out += st.Output
		g.q.Cursor, g.q.Revision = st.Cursor, st.Revision
		if st.State == state {
			return st
		}
		if st.State.Done() || time.Now().After(deadline) {
			g.t.Fatalf("state %s, want %s, printed %q", st.State, state, g.out)
		}
	}
}

func TestRootRunTakesThePasswordOnce(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	g.open(true, "sh", "-c", `echo "pass: correct horse"; printf 'Proceed? [Y/n] '; read -r a; echo "got $a"; exit 3`)
	g.send("correct horse", true)
	if st := g.until(Asking); st.Prompt == nil || !st.Prompt.Confirm || st.Prompt.Text != "Proceed? [Y/n]" {
		t.Fatalf("prompt %+v", st.Prompt)
	}
	g.send("y", false)
	if st := g.until(Ended); st.ExitCode == nil || *st.ExitCode != 3 {
		t.Fatalf("exit %v", st.ExitCode)
	}
	if want := "pass: ••••••\nProceed? [Y/n] y\ngot y\n"; g.out != want {
		t.Fatalf("printed %q, want %q", g.out, want)
	}
}

func TestWrongPasswordRunsNothing(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	ran := filepath.Join(t.TempDir(), "ran")
	g.open(true, "touch", ran)
	g.send("wrong horse", true)
	g.until(Rejected)
	// However long sudo takes to ask again, its refusal is all a reader that
	// followed the run may have seen, and the ended run keeps nothing.
	if _, err := os.Stat(ran); err == nil || strings.TrimPrefix(g.out, "Sorry, try again.\n") != "" {
		t.Fatalf("ran, or printed %q", g.out)
	}
	if st, err := g.r.Status(t.Context(), Query{ID: "run"}); err != nil || st.Output != "" || st.Line != "" {
		t.Fatalf("kept %q and %q, %v", st.Output, st.Line, err)
	}
}

// A root command that prints what sudo says of a wrong password still ran.
func TestRanDespitePasswordWords(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	g.open(true, "sh", "-c", "echo log; echo 'sudo: 1 incorrect password attempt'; exit 1")
	g.send("correct horse", true)
	g.until(Ended)
}

// One password covers the rest of a command run as the user, and its
// ticket ends with it.
func TestUserRunKeepsSudoUntilItEnds(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	g.open(false, "sh", "-c", `stty -echo; printf '[sudo] password for user: '; read -r p; stty echo; echo; echo "was $p"; printf 'Name: '; read -r n`)
	g.send("", false)
	if st := g.until(Asking); !st.Prompt.Hidden {
		t.Fatalf("prompt %+v", st.Prompt)
	}
	g.send("correct horse", true)
	if st := g.until(Asking); st.Prompt.Hidden || st.Prompt.Text != "Name:" {
		t.Fatalf("prompt %+v", st.Prompt)
	}
	run := g.r.get("run")
	run.mu.Lock()
	run.kept = time.Now().Add(-keepEvery)
	run.mu.Unlock()
	renewed := filepath.Join(filepath.Dir(g.r.Sudo), "renewed")
	wait := func(want string) {
		t.Helper()
		var got []byte
		for range 100 {
			if got, _ = os.ReadFile(renewed); string(got) == want {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("sudo saw %q, want %q", got, want)
	}
	wait("sudo -n -v\n")
	g.send("x", false)
	g.until(Ended)
	wait("sudo -n -v\ndropped\n")
	if strings.Contains(g.out, "horse") || !strings.Contains(g.out, "was ••••••") {
		t.Fatalf("printed %q", g.out)
	}
}

func TestStopAndTimeLimit(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	g.open(false, "sh", "-c", `trap '' INT TERM; echo up; while :; do sleep 1; done`)
	g.send("", false)
	g.until(Running)
	if err := g.r.Stop(t.Context(), "run"); err != nil {
		t.Fatal(err)
	}
	g.until(Stopped)

	g = newRig(t)
	g.r.maxActive = 300 * time.Millisecond
	g.open(false, "sleep", "60")
	g.send("", false)
	if st := g.until(Stopped); !st.Overtime {
		t.Fatal("no time limit")
	}
}

func TestInputIsRefused(t *testing.T) {
	t.Parallel()
	g := newRig(t)
	g.open(false, "cat")
	g.send("", false)
	in, _ := Seal(g.key, "run", 0, false, []byte("again"))
	if g.r.Send(t.Context(), in) == nil {
		t.Error("a replayed reply was taken")
	}
	in, _ = Seal(g.key, "run", 1, true, []byte("x"))
	in.Hidden = false
	if g.r.Send(t.Context(), in) == nil {
		t.Error("a hidden reply passed as visible")
	}
	in, _ = Seal(g.key, "run", 1, false, []byte("a\x03"))
	if g.r.Send(t.Context(), in) == nil {
		t.Error("a control key was taken")
	}
}

// TestRealSudo checks the system's own sudo. Give the user's password in
// STAGE_TEST_SUDO_PASSWORD, on a machine or container made for it.
func TestRealSudo(t *testing.T) {
	password := os.Getenv("STAGE_TEST_SUDO_PASSWORD")
	if password == "" {
		t.Skip("needs STAGE_TEST_SUDO_PASSWORD")
	}
	real := func(t *testing.T) *rig {
		g := newRig(t)
		g.r.Sudo = ""
		return g
	}
	t.Run("root", func(t *testing.T) {
		g := real(t)
		g.open(true, "sh", "-c", `id -u; printf 'Password: '; stty -echo; read -r p; stty echo; echo; echo "was $p"`)
		g.send(password, true)
		if st := g.until(Asking); !st.Prompt.Hidden {
			t.Fatalf("prompt %+v", st.Prompt)
		}
		g.send("hunter22", true)
		g.until(Ended)
		if want := "0\nPassword: \nwas ••••••\n"; g.out != want {
			t.Fatalf("printed %q, want %q", g.out, want)
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		g := real(t)
		ran := filepath.Join(t.TempDir(), "ran")
		g.open(true, "touch", ran)
		g.send("not "+password, true)
		g.until(Rejected)
		if _, err := os.Stat(ran); err == nil {
			t.Fatal("ran")
		}
	})
	t.Run("as the user", func(t *testing.T) {
		g := real(t)
		g.open(false, "sh", "-c", `sudo -v && sleep 9 && sudo id -u`)
		g.send("", false)
		if st := g.until(Asking); !st.Prompt.Hidden {
			t.Fatalf("prompt %+v", st.Prompt)
		}
		g.send(password, true)
		run := g.r.get("run")
		for range 4 { // the policy under test forgets a ticket after six seconds
			time.Sleep(2 * time.Second)
			run.mu.Lock()
			run.kept = time.Now().Add(-keepEvery)
			run.mu.Unlock()
		}
		g.until(Ended)
		if !strings.HasSuffix(g.out, "\n0\n") {
			t.Fatalf("printed %q", g.out)
		}
	})
	t.Run("stop root", func(t *testing.T) {
		g := real(t)
		g.open(true, "sh", "-c", `trap '' INT; echo up; while :; do sleep 1; done`)
		g.send(password, true)
		for !strings.Contains(g.out, "up") {
			g.until(Running)
		}
		if err := g.r.Stop(t.Context(), "run"); err != nil {
			t.Fatal(err)
		}
		g.until(Stopped)
	})
}
