package elevate

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// What a screen shows does not depend on how the output arrives, and a
// reader that follows it from its last cursor gets every finished line once.
func FuzzScreenChunks(f *testing.F) {
	f.Add([]byte("get  10%\rget 100%\n\x1b]0;title\x07\x1b[1;32mok\x1b[0m é→\n[sudo] password for user: "), "hunter22", []byte{1})
	f.Add([]byte("token is hunter22 ok\r\n\x1b[?1049h\tab\b\x1b[K\x1b(Bhunter2"), "hunter22", []byte{3, 1, 9})
	f.Add([]byte("\x1b[3GVersion:\x1b[12G1.2\x1b[2D\x1b[9C.\x1b[99999999999999999999Cok\n"), "hunter22", []byte{2})
	f.Add([]byte("\x1bP half a string\x1b"), "", []byte{2})
	f.Fuzz(func(t *testing.T, out []byte, secret string, cuts []byte) {
		if len(out) > 32<<10 || len(secret) > MaxInput || !ValidInput([]byte(secret)) {
			t.Skip()
		}
		var whole, split screen
		whole.hide(secret)
		split.hide(secret)
		whole.write(out)
		var followed strings.Builder
		cursor := int64(0)
		for i, rest := 0, out; len(rest) > 0; i++ {
			n := 1
			if len(cuts) > 0 {
				n += int(cuts[i%len(cuts)])
			}
			n = min(n, len(rest))
			split.write(rest[:n])
			rest = rest[n:]
			from, text, next := split.since(cursor)
			if from != cursor || next != from+int64(len(text)) {
				t.Fatalf("since(%d) gives %d bytes from %d to %d", cursor, len(text), from, next)
			}
			followed.WriteString(text)
			cursor = next
			if len(split.line) > maxLine || len(split.esc) > maxLine || len(split.tail) > 3 {
				t.Fatalf("holds a line of %d, a sequence of %d and %d bytes of a character", len(split.line), len(split.esc), len(split.tail))
			}
		}
		_, done, _ := whole.since(0)
		if followed.String() != done || split.current() != whole.current() || split.last() != whole.last() || split.alt != whole.alt {
			t.Fatalf("whole: %q + %q, alt %v\nsplit: %q + %q, alt %v", done, whole.current(), whole.alt, followed.String(), split.current(), split.alt)
		}
	})
}

// secretRunes are only in the secrets of FuzzScreenHidesReply, so that any
// of them in the output is a leak. Digits, C and D are left out: movements
// need them.
const secretRunes = "ABEFHIJLMNOQRSTUVWXYZΛΨΣΩ\t"

func secretOf(b []byte) string {
	runes := []rune(secretRunes + " ")
	var s strings.Builder
	for _, c := range b[:min(len(b), 64)] {
		s.WriteRune(runes[int(c)%len(runes)])
	}
	return s.String()
}

// drawn is how a command prints reply when it also moves the cursor between
// its characters, or instead of printing its spaces and tabs.
func drawn(reply string, moves []byte) []string {
	var out []string
	for i, r := range []rune(reply) {
		part := string(r)
		if len(moves) > 0 {
			m := moves[i%len(moves)]
			move, n := "", int(m>>3)
			switch m & 7 {
			case 1:
				move = fmt.Sprintf("\x1b[%dC", n)
			case 2:
				move = fmt.Sprintf("\x1b[%dD", n)
			case 3:
				move = fmt.Sprintf("\x1b[%dG", 5*n)
			case 4:
				move = "\x1b[99999999999999999999C"
			case 5:
				move = "\b"
			case 6:
				move = fmt.Sprintf("\x1b[%d;%dH", n, n)
			}
			if move != "" && unicode.IsSpace(r) {
				part = ""
			}
			part = move + part
		}
		out = append(out, part)
	}
	return out
}

// Nothing of a hidden reply that a command prints is shown, wherever and
// however it is drawn on a line, whatever is printed over it later and
// whatever other reply is hidden.
func FuzzScreenHidesReply(f *testing.F) {
	f.Add([]byte("token is "), []byte("hunter22"), []byte(" ok\n"), []byte(nil), uint16(0), []byte(nil))
	f.Fuzz(func(t *testing.T, before, secret, after, other []byte, pad uint16, moves []byte) {
		reply, second := secretOf(secret), secretOf(other)
		if len(reply) < minRedacted || len(before)+len(after) > 1<<10 {
			t.Skip()
		}
		clean := func(b []byte) []byte {
			return []byte(strings.Map(func(r rune) rune {
				if strings.ContainsRune(secretRunes, r) {
					return -1
				}
				return r
			}, string(b)))
		}
		var s screen
		s.hide(second)
		s.hide(reply)
		check := func(when string) {
			_, done, _ := s.since(0)
			if shown := done + s.current(); strings.ContainsAny(shown, secretRunes) {
				t.Fatalf("part of %q is shown %s: %q", reply, when, strings.TrimLeft(shown, "x"))
			}
		}
		s.write([]byte(strings.Repeat("x", int(pad)%(maxLine+64))))
		s.write(clean(before))
		if len(s.esc) > 0 {
			t.Skip() // the sequence would swallow part of the reply
		}
		n := 0
		for i, part := range drawn(reply, moves) {
			s.write([]byte(part))
			if n += utf8.RuneLen([]rune(reply)[i]); n >= minRedacted {
				check("while it is printed")
			}
		}
		for _, b := range clean(after) {
			s.write([]byte{b})
			check("later")
		}
	})
}
