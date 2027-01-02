package cli_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/flexdinesh/stage/server/internal/agentskill"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/capabilities"
)

// Agents follow the guide word for word: every command, flag and tool it names
// exists in the CLI it ships with. The commands run without a server.
func TestGuideNamesWhatExists(t *testing.T) {
	const name = "stagecli"
	text := strings.Join([]string{
		agenttools.GuideAll(name), agenttools.GuideBasics(name), agenttools.RunnerGuide(name),
		agenttools.NewAgentSetup(name).Snippet, agentskill.File(name),
	}, "\n")
	h := newHarness(t)
	h.url = "http://127.0.0.1:1"
	_, usage, _ := h.run("", "help")
	for _, c := range capabilities.All() {
		usage += c.Help
	}

	// Commands whose next word is a verb; the next word of others is prose.
	verbs := []string{"task", "tree", "schedule", "note", "journal", "snippet", "secret", "exec", "project", "machine", "harness", "auth", "setup", "skill", "guide"}
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`\b`+name+` ([a-z][a-z-]*)(?: ([a-z][a-z|-]*))?`).FindAllStringSubmatch(text, -1) {
		if m[1] == "help" || m[1] == "mcp" || m[1] == "command" {
			continue
		}
		var words []string
		if slices.Contains(verbs, m[1]) {
			words = strings.Split(m[2], "|")
		} else {
			words = []string{""}
		}
		for _, verb := range words {
			args := strings.Fields(m[1] + " " + verb)
			line := strings.Join(args, " ")
			if seen[line] {
				continue
			}
			seen[line] = true
			_, _, stderr := h.run("", args...)
			stderr, _, _ = strings.Cut(stderr, "\n") // the usage follows
			if strings.Contains(stderr, "unknown") || strings.Contains(stderr, "was removed") || strings.Contains(stderr, "want ") && strings.Contains(stderr, "verb") {
				t.Errorf("the guide names `stage %s`, which the CLI refuses: %s", line, stderr)
			}
		}
	}
	if len(seen) < 30 {
		t.Errorf("found only %d commands in the guide: %v", len(seen), seen)
	}
	for _, flag := range regexp.MustCompile(`--[a-z][a-z-]+`).FindAllString(text, -1) {
		if !strings.Contains(usage, flag) {
			t.Errorf("the guide names %s, which no help text does", flag)
		}
	}

	_, tools, _ := h.run("", "tools", "--json")
	// Status values and codes with an underscore.
	words := []string{"needs_input", "claim_held", "note_changed", "not_running", "tree_paused", "machines_busy", "reopen_forbidden", "queued_messages"}
	for _, tool := range regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)+\b`).FindAllString(text, -1) {
		if !strings.Contains(tools, `"`+tool+`"`) && !slices.Contains(words, tool) {
			t.Errorf("the guide names %s, which is no Stage tool", tool)
		}
	}
}

func TestGuideTopics(t *testing.T) {
	h := newHarness(t)
	code, basics, _ := h.run("", "guide")
	_, all, _ := h.run("", "guide", "--all")
	if code != 0 {
		t.Fatalf("guide: %d", code)
	}
	for _, topic := range agenttools.GuideTopics {
		code, out, _ := h.run("", "guide", topic.Name)
		if code != 0 || strings.TrimSpace(out) == "" || !strings.Contains(all, strings.TrimSpace(out)[:40]) || !strings.Contains(basics, "\n  "+topic.Name+" ") {
			t.Errorf("guide %s: %d\n%s", topic.Name, code, out)
		}
	}
	if code, _, stderr := h.run("", "guide", "nope"); code != 2 || !strings.Contains(stderr, "plan, work, tree") {
		t.Errorf("unknown topic: %d %s", code, stderr)
	}
}
