package skills

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/skillpack"
)

// Kinds of Change.
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"
)

// Change is one file that differs between two commits.
type Change struct {
	Path   string `json:"path"`
	Change string `json:"change"`
	// Before and After are the file on each side (nil: not there).
	Before *ChangedFile `json:"before"`
	After  *ChangedFile `json:"after"`
	// Binary: not text, so there is no Diff.
	Binary bool `json:"binary"`
	// TooLarge: text too long to compare, so there is no Diff.
	TooLarge bool `json:"tooLarge"`
	// Diff is the lines that differ with some around them, as `diff -u` prints
	// them without its two head lines. "" when only the executable bit does.
	Diff    string `json:"diff"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// ChangedFile is one side of a Change.
type ChangedFile struct {
	Size       int  `json:"size"`
	Executable bool `json:"executable"`
}

// maxCompared is the largest text compared, in bytes.
const maxCompared = 512 << 10

// changes lists what differs between two versions of a skill, by path.
func changes(from, to []skillpack.File) []Change {
	a, b := byPath(from), byPath(to)
	paths := map[string]bool{}
	for p := range a {
		paths[p] = true
	}
	for p := range b {
		paths[p] = true
	}
	out := []Change{}
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		x, was := a[p]
		y, is := b[p]
		if was && is && x.Exec == y.Exec && bytes.Equal(x.Data, y.Data) {
			continue
		}
		c := Change{Path: p, Change: ChangeChanged}
		if was {
			c.Before = &ChangedFile{Size: len(x.Data), Executable: x.Exec}
		} else {
			c.Change = ChangeAdded
		}
		if is {
			c.After = &ChangedFile{Size: len(y.Data), Executable: y.Exec}
		} else {
			c.Change = ChangeRemoved
		}
		switch {
		case !isText(x.Data) || !isText(y.Data):
			c.Binary = true
		case len(x.Data) > maxCompared || len(y.Data) > maxCompared:
			c.TooLarge = true
		default:
			c.Diff, c.Added, c.Removed = diff(string(x.Data), string(y.Data))
		}
		out = append(out, c)
	}
	return out
}

func byPath(files []skillpack.File) map[string]skillpack.File {
	out := map[string]skillpack.File{}
	for _, f := range files {
		out[f.Path] = f
	}
	return out
}

func isText(b []byte) bool { return utf8.Valid(b) && !bytes.ContainsRune(b, 0) }

const (
	// around is how many equal lines show on each side of a change.
	around = 3
	// maxTable bounds the work of one comparison. Above it, the part that
	// differs is shown as all its old lines, then all its new ones.
	maxTable = 4 << 20
)

// edit is one line of a comparison: ' ' in both, '-' only before, '+' only
// after.
type edit struct {
	op   byte
	line string
}

// diff compares two texts line by line.
func diff(from, to string) (text string, added, removed int) {
	a, b := lines(from), lines(to)
	edits := compare(a, b)
	var out strings.Builder
	x, y := 1, 1 // the next line on each side
	for i := 0; i < len(edits); {
		if edits[i].op == ' ' {
			i, x, y = i+1, x+1, y+1
			continue
		}
		// A hunk goes on while the next change is near.
		start, end := max(0, i-around), i
		for j := i; j < len(edits) && j <= end+2*around; j++ {
			if edits[j].op != ' ' {
				end = j
			}
		}
		stop := min(len(edits), end+1+around)
		x, y = x-(i-start), y-(i-start)
		var body strings.Builder
		n, m := 0, 0
		for _, e := range edits[start:stop] {
			if e.op != '+' {
				n++
			}
			if e.op != '-' {
				m++
			}
			switch e.op {
			case '+':
				added++
			case '-':
				removed++
			}
			body.WriteByte(e.op)
			body.WriteString(e.line)
			if !strings.HasSuffix(e.line, "\n") {
				body.WriteString("\n\\ No newline at end of file\n")
			}
		}
		fmt.Fprintf(&out, "@@ -%s +%s @@\n%s", span(x, n), span(y, m), body.String())
		i, x, y = stop, x+n, y+m
	}
	return out.String(), added, removed
}

// span is a hunk's place on one side: an empty one names the line before it.
func span(line, n int) string {
	if n == 0 {
		line--
	}
	return fmt.Sprintf("%d,%d", line, n)
}

func lines(s string) []string {
	l := strings.SplitAfter(s, "\n")
	if l[len(l)-1] == "" {
		l = l[:len(l)-1]
	}
	return l
}

// compare finds the longest common lines of a and b.
func compare(a, b []string) []edit {
	var head, tail []edit
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, edit{' ', a[0]})
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		tail = append(tail, edit{' ', a[len(a)-1]})
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	slices.Reverse(tail)
	if (len(a)+1)*(len(b)+1) > maxTable {
		for _, l := range a {
			head = append(head, edit{'-', l})
		}
		for _, l := range b {
			head = append(head, edit{'+', l})
		}
		return append(head, tail...)
	}
	// common[i*w+j] is how many lines a[i:] and b[j:] share.
	w := len(b) + 1
	common := make([]int32, (len(a)+1)*w)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i*w+j] = common[(i+1)*w+j+1] + 1
			} else {
				common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			head = append(head, edit{' ', a[i]})
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && common[(i+1)*w+j] >= common[i*w+j+1]:
			head = append(head, edit{'-', a[i]})
			i++
		default:
			head = append(head, edit{'+', b[j]})
			j++
		}
	}
	return append(head, tail...)
}
