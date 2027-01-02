package elevate

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// keepOutput is what a run keeps of its output. It is cut back to it
	// at twice the size.
	keepOutput = 256 << 10
	maxLine    = 8 << 10
	columns    = 120 // of the command's terminal
	// A shorter value would blank ordinary output and give itself away.
	minRedacted = 4
	redacted    = "••••••"
)

// screen turns terminal output into lines: it drops control sequences and
// applies carriage returns and the cursor movements within a line, so a
// redrawn progress line stays one line and skipped cells read as spaces.
// It is not a terminal: cursor movement between lines is ignored.
type screen struct {
	done    []byte // finished lines, redacted
	dropped int64  // bytes cut from the front of done
	line    []cell
	col     int
	printed int64  // characters so far
	esc     []byte // an unfinished control sequence
	tail    []byte // an unfinished UTF-8 character
	alt     bool   // the alternate screen is open
	secrets []*secret
	changed bool // line may show a secret that is not hidden yet
}

type cell struct {
	r      rune
	hidden bool  // it was part of a secret, and stays hidden until it is overwritten
	at     int64 // when it was printed, in characters
}

// secret is a value to hide, and how far the output is into printing it. It
// counts as printed whatever movements are between its characters, and a
// movement can stand for its spaces and tabs.
type secret struct {
	text  string
	runes []rune
	from  []int64 // from[n]: when the output that ends with its first n characters began, or 0
	top   int     // the highest n in use
}

func (v *secret) print(r rune, now int64) {
	v.from[0] = now
	top := 0
	for n := min(v.top, len(v.runes)-1); n >= 0; n-- {
		v.from[n+1] = 0
		if v.runes[n] == r && v.from[n] != 0 {
			v.from[n+1] = v.from[n]
			top = max(top, n+1)
		}
	}
	v.top = top
}

func (v *secret) skip(next int64) {
	v.from[0] = next
	for n := 0; n <= v.top && n < len(v.runes); n++ {
		if v.from[n] != 0 && unicode.IsSpace(v.runes[n]) && (v.from[n+1] == 0 || v.from[n] < v.from[n+1]) {
			v.from[n+1] = v.from[n]
			v.top = max(v.top, n+1)
		}
	}
}

func (v *secret) reset() {
	clear(v.from)
	v.top = 0
}

func (s *screen) hide(v string) {
	if len(v) >= minRedacted {
		runes := []rune(v)
		s.secrets = append(s.secrets, &secret{text: v, runes: runes, from: make([]int64, len(runes)+1)})
		s.changed = true
	}
}

func (s *screen) text() string {
	var t strings.Builder
	for _, c := range s.line {
		t.WriteRune(c.r)
	}
	return t.String()
}

// span is where on the line the characters printed since from are.
func (s *screen) span(from int64) (i, j int) {
	for n, c := range s.line {
		if c.at >= from {
			if j == 0 {
				i = n
			}
			j = n + 1
		}
	}
	return i, j
}

func conceal(cells []cell) {
	for i := range cells {
		cells[i].hidden = true
	}
}

// hidePrinted hides the secrets whose last character was just printed or
// skipped, with everything between their first and last one.
func (s *screen) hidePrinted() {
	for _, v := range s.secrets {
		if from := v.from[len(v.runes)]; from != 0 {
			i, j := s.span(from)
			conceal(s.line[i:j])
		}
	}
}

// hideShown hides the secrets the line shows, in whatever order they were
// drawn. It runs before anything printed can be overwritten.
func (s *screen) hideShown() {
	if !s.changed || len(s.secrets) == 0 {
		return
	}
	s.changed = false
	t := s.text()
	for _, v := range s.secrets {
		for rest, col := t, 0; ; {
			before, after, found := strings.Cut(rest, v.text)
			if !found {
				break
			}
			col += utf8.RuneCountInString(before)
			conceal(s.line[col : col+len(v.runes)])
			rest, col = after, col+len(v.runes)
		}
	}
}

// unfinished calls f with each part of the line that is the start of a
// secret, of at least least bytes, and can still become all of it.
func (s *screen) unfinished(least int, f func(i, j int)) {
	if len(s.secrets) == 0 {
		return
	}
	t := s.text()
	for _, v := range s.secrets {
		for n, size := 1, 0; n < len(v.runes) && n <= v.top; n++ {
			size += utf8.RuneLen(v.runes[n-1])
			if v.from[n] != 0 && size >= least {
				if i, j := s.span(v.from[n]); i < j {
					f(i, j)
				}
			}
		}
		for n := min(len(v.text)-1, len(t)); n >= least; n-- {
			if strings.HasSuffix(t, v.text[:n]) {
				f(len(s.line)-utf8.RuneCountInString(v.text[:n]), len(s.line))
				break
			}
		}
	}
}

func show(line []cell) string {
	var t strings.Builder
	for i, c := range line {
		switch {
		case !c.hidden:
			t.WriteRune(c.r)
		case i == 0 || !line[i-1].hidden:
			t.WriteString(redacted)
		}
	}
	return t.String()
}

// current is the unfinished line. A secret still being printed is hidden.
func (s *screen) current() string {
	s.hideShown()
	line := slices.Clone(s.line)
	s.unfinished(minRedacted, func(i, j int) { conceal(line[i:j]) })
	return show(line)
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
	s.finish(len(s.line))
	for _, v := range s.secrets {
		v.reset()
	}
}

// finish ends the line at n. What follows starts the next one.
func (s *screen) finish(n int) {
	s.hideShown()
	s.done = append(s.done, show(s.line[:n])...)
	s.done = append(s.done, '\n')
	s.line = slices.Delete(s.line, 0, n)
	s.col = len(s.line)
	if over := len(s.done) - keepOutput; over > keepOutput {
		if i := bytes.IndexByte(s.done[over:], '\n'); i >= 0 {
			over += i + 1
		}
		s.done = append([]byte(nil), s.done[over:]...)
		s.dropped += int64(over)
	}
}

func (s *screen) put(r rune) {
	s.printed++
	for len(s.line) < s.col {
		s.line = append(s.line, cell{r: ' ', at: s.printed})
	}
	c := cell{r: r, at: s.printed}
	if s.col < len(s.line) {
		s.line[s.col] = c
	} else {
		s.line = append(s.line, c)
	}
	s.col++
	s.changed = true
	for _, v := range s.secrets {
		v.print(r, s.printed)
	}
	s.hidePrinted()
	if len(s.line) >= maxLine {
		// A secret is never split: its start moves to the next line, or is
		// hidden if it is too far back.
		end := len(s.line)
		s.unfinished(1, func(i, j int) {
			if len(s.line)-i > MaxInput {
				conceal(s.line[i:j])
			} else {
				end = min(end, i)
			}
		})
		s.finish(end)
	}
}

// move puts the cursor elsewhere on the line.
func (s *screen) move(col int) {
	s.hideShown()
	s.col = col
	for _, v := range s.secrets {
		v.skip(s.printed + 1)
	}
	s.hidePrinted()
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
			s.move(0)
		case b == '\b':
			s.move(max(0, s.col-1))
		case b == '\t':
			// One character, so that a secret with a tab is found. Redrawn, it
			// takes the place of the tab that is there and the text before it.
			if s.col < len(s.line) {
				if i := slices.IndexFunc(s.line[s.col:min(s.col+8, len(s.line))], func(c cell) bool { return c.r == '\t' }); i > 0 {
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
	case 'C':
		// It stops at the right edge, of the row it is on if the line wraps.
		edge := s.col - s.col%columns + columns - 1
		s.move(min(s.col+count(args), edge, maxLine-1))
	case 'D':
		s.move(max(0, s.col-count(args)))
	case 'G':
		s.move(min(count(args), columns) - 1)
	case 'm':
	case 'h', 'l':
		if args == "?1049" || args == "?47" || args == "?1047" {
			s.alt = final == 'h'
		}
	default:
		// Ignored, but a movement between lines can stand for a space of a
		// secret too.
		s.move(s.col)
	}
}

// count is how far a sequence moves the cursor.
func count(args string) int {
	n, _ := strconv.ParseUint(args, 10, 16) // out of range: the most it can hold
	return max(1, int(n))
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
