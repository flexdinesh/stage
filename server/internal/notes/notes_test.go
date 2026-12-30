package notes

import (
	"fmt"
	"strings"
	"testing"
)

func list(body string) string {
	var out []string
	for _, it := range Items(body) {
		mark := " "
		if it.Done {
			mark = "x"
		}
		out = append(out, fmt.Sprintf("%d@%d[%s]%s", it.N, it.Line, mark, it.Text))
	}
	return strings.Join(out, " ")
}

func TestItems(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"bullets, numbers and nesting": {"- [ ] a\n  more\n  - [x] b\n1. [X] c\n* [ ] d", "1@1[ ]a 2@3[x]b 3@4[x]c 4@5[ ]d"},
		"not items":                    {"[ ] a\n- [] b\n- [ ]\n- [ ]c\ntext - [ ] d", ""},
		"fenced code":                  {"```md\n- [ ] no\n```\n- [ ] yes\n~~~\n```\n- [ ] no\n~~~\n- [x] too", "1@4[ ]yes 2@9[x]too"},
		"fence in an item":             {"- [ ] a\n  ```\n  - [ ] no\n  ```\n- [ ] b", "1@1[ ]a 2@5[ ]b"},
		"indented code":                {"text\n\n    - [ ] no\n\n- a\n\n    - [ ] deep\n\ntext\n\n    - [ ] no", "1@7[ ]deep"},
	} {
		if got := list(c.body); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestTickChangesOnlyItsBoxes(t *testing.T) {
	body := "Intro\n\n- [ ] a $1\n  detail [ ]\n- [x] b\n- [ ] c"
	got, err := Tick(body, []int{1, 2}, true)
	if want := "Intro\n\n- [x] a $1\n  detail [ ]\n- [x] b\n- [ ] c"; err != nil || got != want {
		t.Fatalf("tick: %q, %v", got, err)
	}
	if back, err := Tick(got, []int{1}, false); err != nil || back != body {
		t.Fatalf("untick: %q, %v", back, err)
	}
	if _, err := Tick(body, []int{4}, true); err == nil {
		t.Fatal("ticked an item that is not there")
	}
}

func TestReplaceWantsOneMatch(t *testing.T) {
	if got, err := Replace("a b c", "b", "$0"); err != nil || got != "a $0 c" {
		t.Fatalf("%q, %v", got, err)
	}
	for _, old := range []string{"", "x", "a"} {
		if got, err := Replace("a a", old, "z"); err == nil {
			t.Errorf("replaced %q: %q", old, got)
		}
	}
}

func TestAppend(t *testing.T) {
	for _, c := range [][3]string{
		{"", "\nx\n", "x"},
		{"text\n", "more", "text\n\nmore"},
		{"- [ ] a", "- [ ] b", "- [ ] a\n- [ ] b"},
		{"- [ ] a\n  detail", "- [ ] b", "- [ ] a\n  detail\n- [ ] b"},
		{"- a\n\ntext", "- b", "- a\n\ntext\n\n- b"},
	} {
		if got := Append(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
