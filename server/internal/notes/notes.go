// Package notes reads and edits a note's markdown (ADR 0043). It is the one
// definition of a checklist item: the API numbers items here, and the app,
// CLI and agents name them by that number.
package notes

import (
	"fmt"
	"regexp"
	"strings"
)

// Item is one checklist line. N counts from 1 in reading order; Line is its
// 1-based line in the body.
type Item struct {
	N    int
	Line int
	Text string
	Done bool
}

var (
	itemLine  = regexp.MustCompile(`^([ \t]*(?:[-*+]|[0-9]{1,9}[.)])[ \t]+\[)([ xX])(\][ \t]+)(\S.*)$`)
	listLine  = regexp.MustCompile(`^[ \t]*(?:[-*+]|[0-9]{1,9}[.)])(?:[ \t]|$)`)
	fenceLine = regexp.MustCompile("^[ \t]*(?:(?:[-*+]|[0-9]{1,9}[.)])[ \t]+)?(`{3,}|~{3,})(.*)$")
)

// Items lists body's checklist lines, those in code blocks left out.
func Items(body string) []Item {
	out := []Item{}
	fence := ""   // the open code fence, "" outside one
	list := false // inside a list, where indented lines are not code
	blank := true // the line before was blank
	for i, line := range strings.Split(body, "\n") {
		if m := fenceLine.FindStringSubmatch(line); m != nil {
			switch {
			case fence == "" && !(m[1][0] == '`' && strings.Contains(m[2], "`")):
				fence = m[1]
			case fence != "" && m[1][0] == fence[0] && len(m[1]) >= len(fence) && strings.TrimSpace(m[2]) == "":
				fence = ""
			}
			blank = false
			continue
		}
		if fence != "" {
			continue
		}
		if strings.TrimSpace(line) == "" {
			blank = true
			continue
		}
		indent := indentOf(line)
		if isList := listLine.MatchString(line); isList && (indent < 4 || list) {
			list = true
		} else if indent == 0 && blank {
			list = false
		}
		blank = false
		if indent >= 4 && !list {
			continue
		}
		if m := itemLine.FindStringSubmatch(line); m != nil {
			out = append(out, Item{N: len(out) + 1, Line: i + 1, Text: strings.TrimSpace(m[4]), Done: m[2] != " "})
		}
	}
	return out
}

func indentOf(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4 - n%4
		default:
			return n
		}
	}
	return n
}

// Unticked counts body's open checklist items.
func Unticked(items []Item) int {
	n := 0
	for _, it := range items {
		if !it.Done {
			n++
		}
	}
	return n
}

// Tick sets the numbered items' boxes; nothing else in body changes.
func Tick(body string, numbers []int, done bool) (string, error) {
	items := Items(body)
	lines := strings.Split(body, "\n")
	mark := " "
	if done {
		mark = "x"
	}
	for _, n := range numbers {
		if n < 1 || n > len(items) {
			return "", fmt.Errorf("no checklist item %d: the note has %d", n, len(items))
		}
		it := items[n-1]
		if it.Done == done {
			continue
		}
		lines[it.Line-1] = itemLine.ReplaceAllString(lines[it.Line-1], "${1}"+mark+"${3}${4}")
	}
	return strings.Join(lines, "\n"), nil
}

// Replace swaps the one passage of body that reads old for text.
func Replace(body, old, text string) (string, error) {
	if old == "" {
		return "", fmt.Errorf("the text to replace is empty")
	}
	switch strings.Count(body, old) {
	case 0:
		return "", fmt.Errorf("the text to replace is not in the note")
	case 1:
		return strings.Replace(body, old, text, 1), nil
	}
	return "", fmt.Errorf("the text to replace is in the note more than once: include more of the text around it")
}

// Append adds text at the end of body: as the next line where a list
// continues, else as its own paragraph.
func Append(body, text string) string {
	body, text = strings.TrimRight(body, " \t\n"), strings.Trim(text, "\n")
	if body == "" {
		return text
	}
	first, _, _ := strings.Cut(text, "\n")
	lines := strings.Split(body, "\n")
	for i := len(lines) - 1; i >= 0 && strings.TrimSpace(lines[i]) != ""; i-- {
		if listLine.MatchString(lines[i]) && listLine.MatchString(first) {
			return body + "\n" + text
		}
		// A line under an item belongs to it.
		if indentOf(lines[i]) == 0 {
			break
		}
	}
	return body + "\n\n" + text
}
