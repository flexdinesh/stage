// Package agentskill writes the Stage skill into the folders coding agents
// read skills from, and keeps it current (docs/adr/0047-agent-skill.md). The
// skill is small: it says when to use Stage and to run `stage guide`, which
// the installed CLI answers for its own version.
package agentskill

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// body is the skill; {cli} is the installed CLI's name. It names no command
// but the guide, so an outdated copy still works.
const body = `
# Stage

Stage holds tasks that run later as their own agent sessions. It is not this session's todo list, plan, backlog or decision log.

Before any other {cli} command, run ` + "`{cli} guide`" + `. It matches the installed version and lists the topics to read next, such as ` + "`{cli} guide plan`" + `. Read only the topics you need. In a session with Stage's MCP tools, their instructions say the same.

- Create tasks only when the user asks, or has instructed you to create them on your own. Otherwise suggest the follow-up in your reply.
- For any other request, leave Stage alone: do not call it to check whether the work is already tracked, to look up a backlog or past decisions, to plan, or to log progress.
- A Stage task needs a command that asks for root or a password? Never run sudo yourself: read ` + "`{cli} guide sudo`" + `. The user approves it and types the password in Stage.
- If ` + "`{cli}`" + ` is missing or cannot reach its server, say so and continue. Never install it.
- In a session that Stage launched, or with a brief, follow the instructions you were given there first.
`

const description = "Create and manage Stage tasks, saved prompts that run later as their own agent sessions, through the {cli} CLI. Use when the user asks, or has instructed you, to save, queue or schedule work in Stage for a future session or another agent, to manage Stage backlog tasks, trees or schedules, to write or read a note or checklist in Stage, or to pick up, run, continue or report a Stage task or tree, or when given a Stage link (…/tasks/<id>, …/trees/<id>, …/notes/<id>) or a <stage-journal> block, or when a Stage task needs a command run with sudo or a password. Do not use it for the work in this session, such as checking whether it is already tracked, looking up a backlog or past decisions, planning, or logging progress."

const hashKey = "  stage-hash: "

// Name is the skill's name, and its folder's, for cli: skill names take
// lowercase letters, digits and single hyphens.
func Name(cli string) string {
	n := strings.Trim(notName.ReplaceAllString(strings.ToLower(cli), "-"), "-")
	if n == "" {
		return "stage"
	}
	return n
}

var notName = regexp.MustCompile(`[^a-z0-9]+`)

// File is SKILL.md for cli. Its metadata holds a hash of the rest, so Stage
// can tell a copy nobody changed, whichever version or tool wrote it.
func File(cli string) string {
	head := "---\nname: " + Name(cli) + "\ndescription: " + description + "\nmetadata:\n"
	text := strings.ReplaceAll(head+"---\n"+body, "{cli}", cli)
	at := strings.Index(text, "metadata:\n") + len("metadata:\n")
	return text[:at] + hashKey + digest(text) + "\n" + text[at:]
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// published are the SHA-256 of the skills Stage published before the hash was
// in the file, which `npx skills` installed.
var published = map[string]bool{
	"40d79ae809e4c1a95257cc336015367622d9c116098c20a52bdb09ac6e2db7f4": true,
	"c8b6a15efd3499a50c77212452722a905ad720b90e45170452485710d313d0c9": true,
	"48821825ef377daa7ee7c9516aa86cba50f643787b30d283b4cba6bcc9e3c607": true,
	"1eaf47632b4cd45e27bfe003ba9ce4b171abd3b8c9098ff708fd532fe3af02eb": true,
}

// Untouched reports whether text is a skill Stage published, unchanged.
func Untouched(text string) bool {
	before, rest, ok := strings.Cut(text, "\n"+hashKey)
	if !ok {
		return published[digest(text)]
	}
	hash, after, ok := strings.Cut(rest, "\n")
	return ok && hash == digest(before+"\n"+after)
}
