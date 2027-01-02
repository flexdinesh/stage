package elevate

import (
	"strings"
	"testing"
)

func TestScreen(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"progress line":       {"get  10%\rget  90%\rget 100%\ndone", "get 100%\ndone"},
		"colors and titles":   {"\x1b]0;title\x07\x1b[1;32mok\x1b[0m\n", "ok\n"},
		"redrawn after a tab": {"10 B\tleft\r9 B\tleft\n", "9 B\tleft\n"},
		"erase line":          {"downloading\r\x1b[Kdone\n", "done\n"},
		"backspace":           {"ab\bc\n", "ac\n"},
		"multibyte":           {"é→\n", "é→\n"},
		"installer": {
			"\x1b[?25h\r\r\nSetting\x1b[1Cup\x1b[1CClaude\x1b[1CCode\r\r\n\x1b[3GVersion:\x1b[12G2.1.358\r\r\n" +
				"\x1b[3GNext:\x1b[9GRun\x1b[13Gclaude\x1b[20Gto\x1b[23Gget\x1b[27Gstartet\x1b[1Dd\x1b[999C\r\r\n",
			"\nSetting up Claude Code\n  Version: 2.1.358\n  Next: Run claude to get started\n",
		},
		"secret":              {"token is hunter22 ok\nhunter22", "token is •••••• ok\n••••••"},
		"secret half shown":   {"hunter2", "••••••"},
		"secret out of order": {"xunter22\rh\x1b[3Cz\n", "••••••z••••••\n"},
		"secret beside text":  {"xhunter22x\n", "x••••••x\n"},
	} {
		t.Run(name, func(t *testing.T) {
			// One byte at a time: sequences, characters and secrets split anywhere.
			for _, size := range []int{1, len(c.in)} {
				var s screen
				s.hide("hunter22")
				for in := c.in; in != ""; {
					n := min(size, len(in))
					s.write([]byte(in[:n]))
					in = in[n:]
				}
				_, done, _ := s.since(0)
				if got := done + s.current(); got != c.want {
					t.Errorf("chunks of %d: %q, want %q", size, got, c.want)
				}
			}
		})
	}
}

func TestScreenKeepsTheEnd(t *testing.T) {
	var s screen
	for range 9000 {
		s.write([]byte(strings.Repeat("x", 99) + "\n"))
	}
	from, text, next := s.since(0)
	if next != 900_000 || from == 0 || from+int64(len(text)) != next || len(text) > 2*keepOutput || len(text)%100 != 0 {
		t.Fatalf("from %d, %d bytes, next %d", from, len(text), next)
	}
	if _, text, _ := s.since(next - 100); len(text) != 100 {
		t.Fatalf("since the last line: %d bytes", len(text))
	}
}

func TestQuestion(t *testing.T) {
	for line, want := range map[string]*Prompt{
		":: Proceed with installation? [Y/n] ":      {Confirm: true},
		"Do you want to continue? [y/N]: ":          {Confirm: true},
		"Is this ok (yes/no)? ":                     {Confirm: true},
		"[sudo] password for user: ":                {Hidden: true},
		"[sudo: authenticate] Password: ":           {Hidden: true},
		"Enter passphrase for key '/home/user/k': ": {Hidden: true},
		"Enter a token (starts with abc_): ":        {Hidden: true},
		"==> Packages to cleanBuild? ":              {},
		"Enter a selection (default=all): ":         {},
		"Press Enter to continue":                   {},
		"compiling module 3 of 9":                   nil,
		"reset your password in the settings":       nil,
	} {
		var s screen
		s.write([]byte(line))
		got := question(&s, false)
		if want != nil {
			want.Text = strings.TrimSpace(line)
		}
		if (got == nil) != (want == nil) || got != nil && *got != *want {
			t.Errorf("%q: %+v, want %+v", line, got, want)
		}
	}
}
