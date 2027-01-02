//go:build unix

package elevate

import (
	"bytes"
	"context"
	"crypto/hpke"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

const (
	tick = 100 * time.Millisecond
	// A question is read once the command has been quiet this long: soon
	// for one that names itself, later for a line that only looks like one.
	quietSure  = 400 * time.Millisecond
	quietMaybe = 1500 * time.Millisecond
	// holdOutput keeps sudo's own first words back until it asks or not.
	holdOutput = 1500 * time.Millisecond
	// authWait ends the wait for sudo's password question.
	authWait  = time.Minute
	keepEvery = time.Minute
	// maxActive is how long a command may run, not counting the time it
	// waits for a reply. maxLife counts everything.
	maxActive = 30 * time.Minute
	maxLife   = 24 * time.Hour

	keepOpened = 2 * time.Minute
	keepDone   = time.Hour
	maxLive    = 4
	maxWait    = 25 * time.Second
	settle     = 150 * time.Millisecond
)

var (
	errGone = errors.New("the command is no longer running")
	errBusy = errors.New("too many commands are running on this machine")
)

// Runner runs commands on this machine. The zero value is ready to use.
type Runner struct {
	// Unavailable is why this machine runs none ("": it does).
	Unavailable string
	// PATH is the search path of commands run as the user (nil: this
	// process's).
	PATH func() string

	// Sudo overrides the trusted sudo and maxActive its constant (tests).
	Sudo      string
	maxActive time.Duration

	mu   sync.Mutex
	runs map[string]*run
}

var _ Host = (*Runner)(nil)

// sudoPath is the system's sudo. PATH is never searched: a file the user
// can write must not receive the password.
func (r *Runner) sudoPath() string {
	if r.Sudo != "" {
		return r.Sudo
	}
	for _, p := range []string{"/usr/bin/sudo", "/run/wrappers/bin/sudo", "/usr/local/bin/sudo"} {
		var st unix.Stat_t
		if unix.Stat(p, &st) == nil && st.Uid == 0 && st.Mode&unix.S_IFMT == unix.S_IFREG && st.Mode&unix.S_ISUID != 0 && st.Mode&0o022 == 0 {
			return p
		}
	}
	return ""
}

func (r *Runner) Support(context.Context) (Support, error) {
	if r.Unavailable != "" {
		return Support{Reason: r.Unavailable}, nil
	}
	s := Support{Available: true, Root: r.sudoPath() != "", User: os.Getenv("USER")}
	if u, err := user.Current(); err == nil {
		s.User = u.Username
	}
	s.Home, _ = os.UserHomeDir()
	return s, nil
}

// Busy reports whether a command runs now. An update restarts the worker,
// which would end it.
func (r *Runner) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live() > 0
}

func (r *Runner) live() (n int) {
	for id, run := range r.runs {
		run.mu.Lock()
		switch {
		case run.state == Opening && time.Since(run.at) > keepOpened, run.state.Done() && time.Since(run.at) > keepDone:
			delete(r.runs, id)
		case run.state != Opening && !run.state.Done():
			n++
		}
		run.mu.Unlock()
	}
	return n
}

func (r *Runner) Open(_ context.Context, c Command) (Opened, error) {
	if r.Unavailable != "" {
		return Opened{}, errors.New(r.Unavailable)
	}
	if err := c.Validate(); err != nil {
		return Opened{}, err
	}
	if c.ID == "" {
		return Opened{}, errors.New("a command needs an id")
	}
	if c.Root && r.sudoPath() == "" {
		return Opened{}, errors.New("sudo is not installed on this machine")
	}
	if st, err := os.Stat(c.Dir); err != nil || !st.IsDir() {
		return Opened{}, fmt.Errorf("the folder %s does not exist on this machine", c.Dir)
	}
	key, pub, err := newKey()
	if err != nil {
		return Opened{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.live() >= maxLive {
		return Opened{}, errBusy
	}
	if old := r.runs[c.ID]; old != nil {
		return Opened{}, errors.New("this command was already opened")
	}
	if r.runs == nil {
		r.runs = map[string]*run{}
	}
	limit := r.maxActive
	if limit == 0 {
		limit = maxActive
	}
	r.runs[c.ID] = &run{r: r, c: c, key: key, pub: pub, state: Opening, at: time.Now(), limit: limit, changed: make(chan struct{})}
	return Opened{Key: pub}, nil
}

func (r *Runner) get(id string) *run {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.runs[id]
}

func (r *Runner) Send(_ context.Context, in Input) error {
	run := r.get(in.ID)
	if run == nil {
		return errGone
	}
	return run.send(in)
}

func (r *Runner) Stop(_ context.Context, id string) error {
	run := r.get(id)
	if run == nil {
		return errGone
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	run.stop(Stopped)
	return nil
}

func (r *Runner) Status(ctx context.Context, q Query) (Status, error) {
	run := r.get(q.ID)
	if run == nil {
		return Status{State: Unknown}, nil
	}
	timer := time.NewTimer(min(time.Duration(q.WaitMS)*time.Millisecond, maxWait))
	defer timer.Stop()
	for {
		run.mu.Lock()
		st, changed := run.status(q.Cursor), run.changed
		run.mu.Unlock()
		if st.Revision != q.Revision || st.State.Done() || q.WaitMS <= 0 {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-timer.C:
			return st, nil
		case <-changed:
			time.Sleep(settle) // one answer for a burst of output
		}
	}
}

type run struct {
	r     *Runner
	c     Command
	key   hpke.PrivateKey
	pub   []byte
	limit time.Duration

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced on every change
	revision int64
	state    State
	at       time.Time // opened, started, then ended
	seq      int

	cmd  *exec.Cmd
	tty  *os.File
	keep *os.File // a line here renews sudo's ticket inside the command
	out  screen
	// wrote is when it last printed or was answered. answered holds the
	// question back until it prints again.
	wrote    time.Time
	answered bool
	prompt   *Prompt

	// Root runs: marker is sudo's password question, password is held
	// until it is asked, held keeps output back until then.
	marker   string
	password []byte
	sent     bool
	held     bool
	ended    bool // sudo still ends its question's line

	active   time.Duration
	kept     time.Time // the last ticket renewal (zero: no ticket known)
	stopping State     // the state to end in
	overtime bool
	exit     *int
	exited   chan struct{}
}

func (r *run) bump() {
	r.revision++
	close(r.changed)
	r.changed = make(chan struct{})
}

func (r *run) status(cursor int64) Status {
	st := Status{State: r.state, Revision: r.revision, Prompt: r.prompt, ExitCode: r.exit, Overtime: r.overtime, Key: r.pub, Seq: r.seq, From: cursor, Cursor: cursor}
	if !r.held {
		st.From, st.Output, st.Cursor = r.out.since(cursor)
		st.Line = r.out.current()
	}
	return st
}

func (r *run) send(in Input) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Done() || r.stopping != "" {
		return errGone
	}
	if in.Seq != r.seq {
		return errors.New("this reply was already sent")
	}
	line, err := open(r.key, in)
	if err != nil {
		return err
	}
	r.seq++
	if in.Seq == 0 {
		return r.start(line)
	}
	defer clear(line)
	if in.Hidden {
		r.out.hide(string(line))
		if r.prompt != nil && asksSudo(r.prompt.Text) {
			r.kept = time.Now()
			_, _ = r.keep.Write([]byte("sent\n"))
		}
	}
	r.wrote, r.answered, r.prompt, r.state = time.Now(), true, nil, Running
	r.bump()
	_, err = r.tty.Write(append(line, '\n'))
	return err
}

func asksSudo(line string) bool {
	return strings.Contains(line, "[sudo") || strings.EqualFold(strings.TrimSpace(line), "password:")
}

// keepalive runs "$@" in this shell's place. Beside it, in the same
// session, each empty line on descriptor 3 renews the ticket sudo keeps for
// this terminal, so one approved command asks for the password once. Once it
// read any line, the ticket is dropped when the command ends.
const keepalive = `(
trap '' HUP INT QUIT; k=
while read -r l <&3; do k=1; [ -n "$l" ] || "$0" -n -v; done
[ -z "$k" ] || "$0" -k
) </dev/null >/dev/null 2>&1 &
exec 3<&-
exec "$@"`

// start takes ownership of password.
func (r *run) start(password []byte) error {
	defer func() {
		if r.password == nil {
			clear(password)
		}
	}()
	sudo := r.r.sudoPath()
	path := os.Getenv("PATH")
	if r.c.Root {
		r.marker = "STAGE-" + rand.Text()[:12] + ":"
		r.cmd = exec.Command(sudo, append([]string{"-k", "-p", r.marker, "--"}, r.c.Argv...)...)
		r.held = true
	} else {
		if sudo == "" {
			sudo = "/usr/bin/true"
		}
		r.cmd = exec.Command("/bin/sh", append([]string{"-c", keepalive, sudo}, r.c.Argv...)...)
		if r.r.PATH != nil {
			path = r.r.PATH()
		}
		in, out, err := os.Pipe()
		if err != nil {
			return err
		}
		defer in.Close()
		r.cmd.ExtraFiles, r.keep = []*os.File{in}, out
	}
	r.cmd.Dir, r.cmd.Env = r.c.Dir, environ(path, r.c.Dir)
	tty, err := pty.StartWithSize(r.cmd, &pty.Winsize{Rows: 40, Cols: 120})
	if err != nil {
		if r.keep != nil {
			r.keep.Close()
		}
		r.state, r.at, r.stopping = Unknown, time.Now(), Unknown
		r.bump()
		return errors.New("the command could not be started on this machine")
	}
	if r.c.Root {
		r.password = password
		r.out.hide(string(password))
	}
	r.tty, r.state, r.at, r.wrote = tty, Running, time.Now(), time.Now()
	r.exited = make(chan struct{})
	r.bump()
	drained := make(chan struct{})
	go r.read(drained)
	go r.watch()
	go r.wait(drained)
	return nil
}

// environ is this process's environment without Stage's own settings,
// told that nothing here can draw.
func environ(path, dir string) []string {
	out := []string{}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "PATH", "PWD", "TERM", "PAGER", "SYSTEMD_PAGER", "GIT_PAGER", "NO_COLOR", "NOTIFY_SOCKET", "LISTEN_FDS", "LISTEN_PID", "INVOCATION_ID":
			continue
		}
		if !strings.HasPrefix(k, "STAGE_") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+path, "PWD="+dir, "TERM=dumb", "PAGER=cat", "SYSTEMD_PAGER=cat", "GIT_PAGER=cat", "NO_COLOR=1")
}

func (r *run) read(drained chan struct{}) {
	defer close(drained)
	buf := make([]byte, 32<<10)
	for {
		if awaitOutput(r.tty) != nil {
			return
		}
		n, err := r.tty.Read(buf)
		if n > 0 {
			r.mu.Lock()
			r.out.write(buf[:n])
			if r.ended && len(r.out.done) > 0 {
				r.ended = false
				if line, rest, _ := bytes.Cut(r.out.done, []byte("\n")); len(bytes.TrimSpace(line)) == 0 {
					r.out.done = rest
				}
			}
			r.wrote, r.answered = time.Now(), false
			r.authenticate()
			r.bump()
			r.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// echo reads how the terminal takes typing now: hidden is a program
// reading one line without showing it.
func (r *run) echo() (off, hidden bool) {
	c, err := r.tty.SyscallConn()
	if err != nil {
		return false, false
	}
	_ = c.Control(func(fd uintptr) {
		if t, err := unix.IoctlGetTermios(int(fd), getTermios); err == nil {
			off = t.Lflag&unix.ECHO == 0
			hidden = off && t.Lflag&unix.ICANON != 0
		}
	})
	return off, hidden
}

// asked: sudo's password question is the line it stopped at (sudo-rs wraps
// it). A line that only contains the marker is not it.
func (r *run) asked() bool {
	line := strings.TrimSpace(string(r.out.line))
	return r.marker != "" && (line == r.marker || strings.HasPrefix(line, "[sudo: "+r.marker))
}

// authenticate answers sudo's question once. Asked again, the password was
// wrong: the run ends before another is tried.
func (r *run) authenticate() {
	if r.stopping != "" || !r.asked() {
		return
	}
	if r.password == nil {
		r.held = true // nothing ran: sudo's own words stay out while it ends
		r.stop(Rejected)
		return
	}
	if off, _ := r.echo(); !off {
		return // watch tries again
	}
	if r.held {
		r.out.done, r.out.dropped = nil, 0
	}
	r.out.line, r.out.col = nil, 0
	_, _ = r.tty.Write(append(r.password, '\n'))
	clear(r.password)
	r.password, r.sent, r.ended, r.held, r.answered, r.wrote = nil, true, true, false, true, time.Now()
}

// watch follows a quiet command: what it asks, its time and its ticket.
func (r *run) watch() {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-r.exited:
			return
		case <-t.C:
		}
		r.mu.Lock()
		r.step(time.Now())
		r.mu.Unlock()
	}
}

func (r *run) step(now time.Time) {
	if r.stopping != "" {
		return
	}
	r.authenticate()
	if r.password != nil && now.Sub(r.at) > authWait {
		clear(r.password)
		r.password = nil
	}
	if r.held && (len(r.out.done) > 0 || len(r.out.line) > 0) && now.Sub(r.wrote) > holdOutput {
		r.held = false
		r.bump()
	}
	if !r.kept.IsZero() && now.Sub(r.kept) >= keepEvery {
		r.kept = now
		_, _ = r.keep.Write([]byte{'\n'})
	}
	state, prompt := Running, (*Prompt)(nil)
	if r.out.alt {
		state = Screen
	} else if quiet := now.Sub(r.wrote); !r.held && !r.answered && quiet >= quietSure {
		_, hidden := r.echo()
		if p := question(&r.out, hidden); p != nil && (p.Hidden || p.Confirm || quiet >= quietMaybe) {
			state, prompt = Asking, p
		}
	}
	if state == Running {
		r.active += tick
	}
	if state != r.state || (prompt == nil) != (r.prompt == nil) || prompt != nil && *prompt != *r.prompt {
		r.state, r.prompt = state, prompt
		r.bump()
	}
	if r.active > r.limit || now.Sub(r.at) > maxLife {
		r.overtime = true
		r.stop(Stopped)
	}
}

// stop ends the run in state to. Root processes take no signals from this
// user, so the terminal carries them: interrupt first, then hang up.
func (r *run) stop(to State) {
	if r.state.Done() || r.stopping != "" {
		return
	}
	r.stopping = to
	if r.state == Opening {
		r.state, r.at = to, time.Now()
		r.bump()
		return
	}
	_, _ = r.tty.Write([]byte{3})
	go func() {
		group := -r.cmd.Process.Pid
		for _, next := range []struct {
			wait time.Duration
			act  func()
		}{
			{3 * time.Second, func() { _ = syscall.Kill(group, syscall.SIGTERM) }},
			{2 * time.Second, func() { r.tty.Close() }},
			{2 * time.Second, func() { _ = syscall.Kill(group, syscall.SIGKILL) }},
			{5 * time.Second, func() { r.finish(Unknown, nil) }},
		} {
			select {
			case <-r.exited:
				return
			case <-time.After(next.wait):
				next.act()
			}
		}
	}()
}

// refused is all that sudo prints when it gives up by itself. A command that
// ran may print the same line among others.
var refused = regexp.MustCompile(`(?i)^\s*(sorry, try again\.?\s*)?sudo(-rs)?: (\d+ incorrect (password|authentication) attempts?|maximum \d+ incorrect authentication attempts?)\s*$`)

func (r *run) wait(drained chan struct{}) {
	err := r.cmd.Wait()
	close(r.exited)
	select {
	case <-drained:
	case <-time.After(500 * time.Millisecond): // something it left behind holds the terminal
	}
	r.tty.Close()
	code := r.cmd.ProcessState.ExitCode()
	if ws, ok := r.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
	if err != nil && code == 0 && !errors.Is(err, io.EOF) {
		code = 1
	}
	r.finish(Ended, &code)
}

func (r *run) finish(state State, code *int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state.Done() {
		return
	}
	if r.keep != nil {
		r.keep.Close()
	}
	r.held = false
	if len(r.out.line) > 0 {
		r.out.newline()
	}
	if state == Ended {
		switch {
		case r.stopping != "":
			state, code = r.stopping, nil
		case r.sent && *code == 1 && refused.Match(r.out.done):
			state, code = Rejected, nil // a policy of one try: sudo has already given up
		}
	}
	if state == Rejected {
		r.out = screen{}
	}
	clear(r.password)
	r.password, r.out.secrets, r.key = nil, nil, nil
	r.state, r.exit, r.prompt, r.at = state, code, nil, time.Now()
	r.bump()
}
