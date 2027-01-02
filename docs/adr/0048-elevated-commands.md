# ADR 0048: Elevated commands

Status: accepted (2027-01-02), Stage task #1399. Relates to
[ADR 0002](0002-machines-and-workers.md) (workers) and
[ADR 0046](0046-one-time-secrets.md) (one-time secrets). A machine's packages
([ADR 0051](0051-machine-packages.md)) run as such commands, never as root.

## Context

An agent that needs `apt install` or a maintenance script that calls `sudo`
stops: its session has no terminal to type a password in, and a password must
never reach the agent. One-time secrets send a value to a fixed, preconfigured
program. They can't run a command nobody foresaw, show what it prints or answer
what it asks next.

Tools that run commands for agents solve the second half the same way: a
pseudo-terminal, the output as text, and a way to send a line back. Terminal
panes in a browser solve it too, but give everything to whoever opens one.

## Decision

1. **An agent asks, a person decides.** The agent sends one exact command with
   a reason. The person reads it in Stage and runs it once or denies it. A
   person can also type a command on a machine's page. Agents never approve,
   reply or stop.
2. **Two ways to run.** As root, the command is `sudo` with the exact
   arguments, and the password is given with the approval. As the user, for
   programs that call `sudo` themselves or refuse root, and the password is
   given when `sudo` asks. `sudo` has no other use in Stage and no configured
   rule is needed.
3. **The password is asked for every time and never kept.** The
   server seals it to a key made for that run on that machine (HPKE) and clears
   its copy, so the worker channel, the logs and the database never hold it in
   the clear. The
   runner writes it only to `sudo`'s own question, which carries a random
   marker, while the terminal does not echo. A second question means it was
   wrong: the run ends without another try, and the approval waits again. Hidden replies take the same way.
4. **One password covers one approved command.** A script can call `sudo`
   several times over half an hour. The runner renews the ticket inside that
   command's own terminal session and drops it when the command ends. So
   anything the command runs can use root until then, and the approval says so.
5. **No terminal, but every question can be answered.** The machine runs the
   command in a pseudo-terminal and reduces what it prints to lines. When it
   goes quiet on an unfinished line that reads like a question, or stops
   echoing, Stage shows the question with Yes and No, a field, or a hidden
   field, and notifies. A reply field is always one press away, since this is a
   guess. Full-screen programs are refused: Stage says so and offers Stop.
6. **Agents see what any terminal would show them, less the secrets.** Output
   and visible replies go to the agent. A hidden reply or password is removed
   from everything printed after it.
7. **A request waits up to 24 hours,** so a scheduled task can ask at night. The
   agent may end its turn. Stage sends its session the result, once, unless the
   agent read it itself. A command runs for 30 minutes at most, not counting the
   time it waits for the person.
8. **The machine keeps the run.** The server only follows it, so a lost
   connection or a server restart does not end a command. A worker restart does,
   and reads `lost`. A worker refuses an update while a command runs.
   Once the run it belongs to is over, the server stops it, since nobody could
   answer it.
9. **The record is the command and its result.** What a command printed stays in
   the server's memory for an hour. Commands are kept for 90 days.
10. **On for every machine,** with a switch per machine. Without an approval
    nothing runs, so there is nothing to set up. A server in a container has no
    machine of its own to run on and says so.

## Who can answer

On a shared server: the account that started the run, in its signed-in
browser, and only on a machine it may use. That was its owner alone; since
[ADR 0050](0050-exec-beyond-one-machine.md#stage-1-another-machine) it is also
whoever holds a grant on the machine. In personal mode, which has no sign-in:
Stage's own page over HTTPS, on the computer it runs on, or in the desktop app.
A page on plain HTTP can't send a password.

## Limits

- **Personal mode trusts its network and its own account.** A process there can
  forge the page's request and approve a command as the user, which it could
  run anyway. Root needs the password. Use shared access where that is not
  enough.
- **Only root approvals check who asks for the password.** A command that runs
  as the user can print a question that looks like `sudo`'s and keep the answer.
  Read what you approve, as in any terminal.
- **The machine sees the password.** Someone who controls the worker's account
  can replace the worker. They could also replace `sudo` in that user's shell.
- **A wrong password can count twice towards an account lockout.** `sudo` has
  asked again by the time Stage knows, and `pam_faillock` counts the broken-off
  question too. The user can't end `sudo` any sooner.
- Redaction removes the exact value, however the cursor moves along the line
  while it is printed, not an encoding of it.
- The output is lines, not a screen. A program that moves up and redraws part of
  a line adds a line, with spaces where it kept what was there.

## Rejected

- **Remembering the password or a sudo ticket between commands.** One approval
  would then cover commands nobody read.
- **`NOPASSWD` rules or a root helper service.** Both give every process of that
  account root for good.
- **`SUDO_ASKPASS`.** The helper can't tell which command asks, covers only
  `sudo`, and leaves every other question unanswered.
- **A terminal in the browser.** It answers more, but it is a shell, not one
  reviewed command.
