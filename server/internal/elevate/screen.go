package elevate

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// keepOutput is what a run keeps of its output. It is cut back to it
	// at twice the size.
	keepOutput = 256 << 10
	maxLine    = 8 << 10
	// A shorter value would blank ordinary output and give itself away.
	minRedacted = 4
	redacted    = "••••••"
)

// screen turns terminal output into lines: it drops control sequences and
// applies carriage returns, so a redrawn progress line stays one line.
// It is not a terminal: cursor movement between lines is ignored.
type screen struct {
	done    []byte // finished lines, redacted
	dropped int64  // bytes cut from the front of done
	line    []rune
	col     int
	esc     []byte // an unfinished control sequence
	tail    []byte // an unfinished UTF-8 character
	alt     bool   // the alternate screen is open
	secrets []string
}

func (s *screen) hide(v string) {
	if len(v) >= minRedacted {
		s.secrets = append(s.secrets, v)
		// A secret can contain another: the longest is replaced first.
		slices.SortStableFunc(s.secrets, func(a, b string) int { return len(b) - len(a) })
	}
}

// printing is the end of t that is a secret, or the start of one.
func (s *screen) printing(t string) string {
	n := 0
	for _, v := range s.secrets {
		for i := min(len(v), len(t)); i > n; i-- {
			if strings.HasSuffix(t, v[:i]) {
				n = i
			}
		}
	}
	return t[len(t)-n:]
}

func (s *screen) redact(t string) string {
	for _, v := range s.secrets {
		t = strings.ReplaceAll(t, v, redacted)
	}
	return t
}

// current is the unfinished line. A secret still being printed is cut.
func (s *screen) current() string {
	t := s.redact(strings.TrimRight(string(s.line), "\x00"))
	for _, v := range s.secrets {
		for n := len(v) - 1; n >= minRedacted; n-- {
			if strings.HasSuffix(t, v[:n]) {
				return t[:len(t)-n] + redacted
			}
		}
	}
	return t
}

// last is the last line with text.
func (s *screen) last() string {
	if t := strings.TrimSpace(s.current()); t != "" {
		return t
	}
	done := bytes.TrimRight(s.done, " \t\n")
	return strings.TrimSpace(string(done[bytes.LastIndexByte(done, '\n')+1:]))
}

func (s *screen) newline() {
	s.done = append(s.done, s.redact(string(s.line))...)
	s.done = append(s.done, '\n')
	s.line, s.col = s.line[:0], 0
	if over := len(s.done) - keepOutput; over > keepOutput {
		if i := bytes.IndexByte(s.done[over:], '\n'); i >= 0 {
			over += i + 1
		}
		s.done = append([]byte(nil), s.done[over:]...)
		s.dropped += int64(over)
	}
}

func (s *screen) put(r rune) {
	for len(s.line) < s.col {
		s.line = append(s.line, ' ')
	}
	if s.col < len(s.line) {
		s.line[s.col] = r
	} else {
		s.line = append(s.line, r)
	}
	s.col++
	if len(s.line) >= maxLine {
		// A secret is never split: it moves to the next line.
		rest := []rune(s.printing(string(s.line)))
		s.line = s.line[:len(s.line)-len(rest)]
		s.newline()
		s.line, s.col = append(s.line, rest...), len(rest)
	}
}

func (s *screen) write(p []byte) {
	p = append(s.tail, p...)
	s.tail = nil
	for len(p) > 0 {
		b := p[0]
		if len(s.esc) > 0 {
			s.escape(b)
			p = p[1:]
			continue
		}
		switch {
		case b == 0x1b:
			s.esc = append(s.esc, b)
		case b == '\n':
			s.newline()
		case b == '\r':
			s.col = 0
		case b == '\b':
			s.col = max(0, s.col-1)
		case b == '\t':
			// One character, so that a secret with a tab is found. Redrawn, it
			// takes the place of the tab that is there and the text before it.
			if s.col < len(s.line) {
				if i := slices.Index(s.line[s.col:min(s.col+8, len(s.line))], '\t'); i > 0 {
					s.line = slices.Delete(s.line, s.col, s.col+i)
				}
			}
			s.put('\t')
		case b < 0x20 || b == 0x7f:
		default:
			if !utf8.FullRune(p) {
				s.tail = append([]byte(nil), p...)
				return
			}
			r, n := utf8.DecodeRune(p)
			s.put(r)
			p = p[n:]
			continue
		}
		p = p[1:]
	}
}

// escape takes one more byte of a control sequence and acts on the few
// that change a line.
func (s *screen) escape(b byte) {
	s.esc = append(s.esc, b)
	n := len(s.esc)
	if n == 2 {
		if b != '[' && b != ']' && b != 'P' && b != '_' && b != '^' && b != '(' && b != ')' {
			s.esc = nil
		}
		return
	}
	switch s.esc[1] {
	case '(', ')':
		s.esc = nil
	case '[':
		if b >= 0x40 && b <= 0x7e {
			s.csi(string(s.esc[2:n-1]), b)
			s.esc = nil
		}
	default: // a string, ended by BEL or ESC \
		if b == 0x07 || b == '\\' && s.esc[n-2] == 0x1b {
			s.esc = nil
		}
	}
	if len(s.esc) > maxLine {
		s.esc = nil
	}
}

func (s *screen) csi(args string, final byte) {
	switch final {
	case 'K':
		switch args {
		case "", "0":
			s.line = s.line[:min(s.col, len(s.line))]
		case "2":
			s.line = s.line[:0]
		}
	case 'G':
		if args == "" || args == "1" {
			s.col = 0
		}
	case 'h', 'l':
		if args == "?1049" || args == "?47" || args == "?1047" {
			s.alt = final == 'h'
		}
	}
}

// since is the finished output from cursor on.
func (s *screen) since(cursor int64) (from int64, text string, next int64) {
	next = s.dropped + int64(len(s.done))
	from = min(max(cursor, s.dropped), next)
	return from, string(s.done[from-s.dropped:]), next
}

// A question is known by its words: once sudo relays a command's terminal,
// whether typing is shown says nothing about the command itself.
var (
	secretLine  = regexp.MustCompile(`(?i)(password|passphrase|passcode|passwort|mot de passe|contraseña|token|api\s*key|secret|verification code|authentication code|\botp\b|one[\s-]?time (code|password)|\b2fa\b|\bmfa\b|\bpin\b)[^\n]*[:?>]$`)
	confirmLine = regexp.MustCompile(`(?i)[\[(]\s*(y(es)?\s*/\s*n(o)?)\s*[\])][:?]?\s*$`)
	askingLine  = regexp.MustCompile(`([:?>]|[\])][:?]?|==>)$`)
	anyKeyLine  = regexp.MustCompile(`(?i)press (any key|enter|return)|hit enter`)
)

// question reads the line a quiet command stopped at. hidden: its terminal
// reads a line without showing it.
func question(s *screen, hidden bool) *Prompt {
	line := strings.TrimSpace(s.current())
	if line == "" {
		if !hidden {
			return nil
		}
		line = s.last()
	}
	p := Prompt{Text: line, Hidden: hidden || secretLine.MatchString(line), Confirm: confirmLine.MatchString(line)}
	if !p.Hidden && !p.Confirm && !askingLine.MatchString(line) && !anyKeyLine.MatchString(line) {
		return nil
	}
	if p.Hidden {
		p.Confirm = false
	}
	return &p
}
