package elevate

import (
	"strings"
	"testing"
)

// What a screen shows does not depend on how the output arrives, and a
// reader that follows it from its last cursor gets every finished line once.
func FuzzScreenChunks(f *testing.F) {
	f.Add([]byte("get  10%\rget 100%\n\x1b]0;title\x07\x1b[1;32mok\x1b[0m é→\n[sudo] password for user: "), "hunter22", []byte{1})
	f.Add([]byte("token is hunter22 ok\r\n\x1b[?1049h\tab\b\x1b[K\x1b(Bhunter2"), "hunter22", []byte{3, 1, 9})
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
// of them in the output is a leak.
const secretRunes = "ABCDEFHIJLMNOQRSTUVWXYZ0Ω"

func secretOf(b []byte) string {
	runes := []rune(secretRunes)
	var s strings.Builder
	for _, c := range b[:min(len(b), 64)] {
		s.WriteRune(runes[int(c)%len(runes)])
	}
	return s.String()
}

// Nothing of a hidden reply that a command prints is shown, wherever it
// lands on a line and whatever other reply is hidden. Not covered: a reply
// with a tab, which the screen shows as spaces, and a printed reply that is
// then partly overwritten.
func FuzzScreenHidesReply(f *testing.F) {
	f.Add([]byte("token is "), []byte("hunter22"), []byte(" ok\n"), []byte(nil), uint16(0))
	f.Fuzz(func(t *testing.T, before, secret, after, other []byte, pad uint16) {
		reply, second := secretOf(secret), secretOf(other)
		if len(reply) < minRedacted || len(before)+len(after) > 1<<10 {
			t.Skip()
		}
		clean := func(b []byte, drop string) []byte {
			return []byte(strings.Map(func(r rune) rune {
				if strings.ContainsRune(secretRunes+drop, r) {
					return -1
				}
				return r
			}, string(b)))
		}
		var s screen
		s.hide(second)
		s.hide(reply)
		shown := func() string {
			_, done, _ := s.since(0)
			return strings.TrimLeft(done+s.current(), "x")
		}
		s.write([]byte(strings.Repeat("x", int(pad)%(maxLine+64))))
		s.write(clean(before, ""))
		if len(s.esc) > 0 {
			t.Skip() // the sequence would swallow part of the reply
		}
		atEnd := s.col == len(s.line)
		for i, r := range reply {
			s.write([]byte(string(r)))
			if n := i + len(string(r)); atEnd && n >= minRedacted && strings.Contains(shown(), reply[:n]) {
				t.Fatalf("%q is shown while %q is printed: %q", reply[:n], reply, shown())
			}
		}
		for _, b := range append([]byte{' '}, clean(after, "\r\b\x1b")...) {
			if i := strings.IndexAny(shown(), secretRunes); i >= 0 {
				t.Fatalf("part of %q is shown: %q", reply, shown()[i:])
			}
			s.write([]byte{b})
		}
	})
}
