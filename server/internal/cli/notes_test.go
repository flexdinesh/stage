package cli_test

import (
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// The note commands an agent and a person share: text from stdin, edits in
// place, ticks by number, and who changed it last.
func TestNoteCommands(t *testing.T) {
	h := newHarness(t)
	agent := map[string]string{"T3CODE_THREAD_ID": "th-1"}
	note := func(env map[string]string, stdin string, args ...string) contract.Note {
		t.Helper()
		h.env = env
		code, out, stderr := h.run(stdin, append([]string{"note"}, append(args, "--json")...)...)
		if code != 0 {
			t.Fatalf("note %v: %d %s", args, code, stderr)
		}
		return decode[contract.Note](t, out)
	}
	n := note(agent, "Before launch\n\n- [ ] Pay, live\n- [ ] Invoice\n", "add", "--title", "Checkout", "--body-file", "-")
	if len(n.Items) != 2 || n.Items[0].Text != "Pay, live" || n.UpdatedBy != contract.ByAgent {
		t.Fatalf("added %+v", n)
	}
	n = note(nil, "", "tick", "1", "2", "1")
	if n.Unticked != 0 || n.UpdatedBy != contract.ByUser {
		t.Fatalf("ticked %+v", n)
	}
	n = note(agent, "", "edit", "1", "--replace", "Pay, live", "--with", "Pay by card", "--replace", "Before launch", "--with", "Before the launch")
	n = note(agent, "", "append", "1", "- [ ] Refund")
	if n.Body != "Before the launch\n\n- [x] Pay by card\n- [x] Invoice\n- [ ] Refund" {
		t.Fatalf("edited %q", n.Body)
	}
	h.env = nil
	if code, out, _ := h.run("", "note", "show", "1"); code != 0 || !strings.Contains(out, "  3  - [ ] Refund\n") || !strings.Contains(out, "revision 4 by agent") {
		t.Fatalf("show: %d %s", code, out)
	}
	if code, out, _ := h.run("", "note", "show", "1", "--raw"); code != 0 || out != n.Body+"\n" {
		t.Fatalf("show --raw: %d %q", code, out)
	}
	if code, _, stderr := h.run("", "note", "edit", "1", "--body", "all new"); code != 2 || !strings.Contains(stderr, "--revision") {
		t.Fatalf("body without a revision: %d %s", code, stderr)
	}
	if code, _, stderr := h.run("", "note", "edit", "1", "--body", "all new", "--revision", "1"); code != 1 || !strings.Contains(stderr, "Read it again") {
		t.Fatalf("stale body: %d %s", code, stderr)
	}
	note(nil, "", "archive", "1")
	if code, out, _ := h.run("", "note", "ls"); code != 0 || !strings.Contains(out, "no notes") {
		t.Fatalf("ls: %d %s", code, out)
	}
	if code, out, _ := h.run("", "note", "ls", "--status", "all", "--q", "refund", "--unticked"); code != 0 || !strings.Contains(out, "2 of 3") {
		t.Fatalf("ls --q: %d %s", code, out)
	}
	if code, _, stderr := h.run("", "note", "rm", "1"); code != 0 {
		t.Fatalf("rm: %d %s", code, stderr)
	}
}
