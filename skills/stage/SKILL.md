---
name: stage
description: Create and manage Stage tasks, saved prompts that run later as their own agent sessions, through the stage CLI. Use when the user asks, or has instructed you, to save, queue or schedule work in Stage for a future session or another agent, to manage Stage backlog tasks, trees or schedules, to write or read a note or checklist in Stage, or to pick up, run, continue or report a Stage task or tree, or when given a Stage link (…/tasks/<id>, …/trees/<id>, …/notes/<id>) or a <stage-journal> block, or when a Stage task needs a command run with sudo or a password. Do not use it for the work in this session, such as checking whether it is already tracked, looking up a backlog or past decisions, planning, or logging progress.
metadata:
  stage-hash: 5e1ce8f7480fb30156d870493d804a8507bbf4161fba1a5b6c0674c8ca1b2f63
---

# Stage

Stage holds tasks that run later as their own agent sessions. It is not this session's todo list, plan, backlog or decision log.

Before any other stage command, run `stage guide`. It matches the installed version and lists the topics to read next, such as `stage guide plan`. Read only the topics you need. In a session with Stage's MCP tools, their instructions say the same.

- Create tasks only when the user asks, or has instructed you to create them on your own. Otherwise suggest the follow-up in your reply.
- For any other request, leave Stage alone: do not call it to check whether the work is already tracked, to look up a backlog or past decisions, to plan, or to log progress.
- A Stage task needs a command that asks for root or a password? Never run sudo yourself: read `stage guide sudo`. The user approves it and types the password in Stage.
- If `stage` is missing or cannot reach its server, say so and continue. Never install it.
- In a session that Stage launched, or with a brief, follow the instructions you were given there first.
