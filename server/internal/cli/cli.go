// Package cli is the stage command line: task, tree, schedule and session
// commands over the REST API (agenttools operations), the stdio MCP server
// and agent setup helpers. `stage` with no args (or `serve`) runs the
// server instead (cmd/stage).
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agenttools"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/client"
	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// URLEnv overrides the server address.
const URLEnv = "STAGE_URL"

// Env is the process environment (injectable for tests).
type Env struct {
	// The entry point selects the product. Only Stage supplies a schema.
	product        product
	Schema         int64
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	Caller         agentctx.Caller
	Home           string
	// Executable is this binary's path (registered as the stdio MCP command).
	Executable string
	// Exec runs an external command (claude / codex mcp add).
	Exec func(name string, args ...string) error
	// LookPath reports whether a command is installed.
	LookPath func(name string) error
	// Which is a command's path on PATH (setup --check); nil: unknown.
	Which func(name string) (string, error)
	// Service is the `stage service` environment; nil is the real one.
	Service func() service.Deps
	// Install is the installer's environment; nil is the real one.
	Install func() install.Deps
	// Releases is where `stage update` finds releases; nil is GitHub.
	Releases install.Source
	// Commits is where a Stage Dev worker update finds main's commits
	// and install-dev.sh; nil is GitHub.
	Commits install.Commits
	// ReadPassword reads a terminal password without echo. Nil uses Stdin.
	ReadPassword func() ([]byte, error)
}

// CLIName is this identity's installed CLI name, which agent guidance names.
func (e Env) CLIName() string { return install.CLIName(e.Home, buildinfo.Identity) }

// OSEnv is the real process environment.
func OSEnv() Env {
	home, _ := os.UserHomeDir()
	exe, err := os.Executable()
	if err != nil {
		exe = "stage"
	}
	return Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Caller: agentctx.FromEnv(), Home: home, Executable: exe,
		Exec: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			return cmd.Run()
		},
		LookPath: func(name string) error { _, err := exec.LookPath(name); return err },
		Which:    exec.LookPath,
	}
}

// UsageError prints usage and exits 2. missing: the command, verb, flag or
// tool is unknown to this CLI, which a newer server may have (ADR 0028).
type UsageError struct {
	msg     string
	missing bool
}

func (e UsageError) Error() string { return e.msg }

// Usagef reports an invalid command or flag and requests product-specific help.
func Usagef(format string, a ...any) error { return UsageError{msg: fmt.Sprintf(format, a...)} }

// missingf is usagef for a command, verb, flag or tool this CLI lacks.
func missingf(format string, a ...any) error {
	return UsageError{msg: fmt.Sprintf(format, a...), missing: true}
}

// errTimeout: task wait timed out (exit 3).
var errTimeout = errors.New("timed out")

// Each entry point registers only its own commands and OS dependencies.
// The linker can drop the other product's handlers and help text.
type product struct {
	role      service.Role
	usage     string
	commands  func(context.Context, Env, []string) error
	installer func(io.Writer, func() service.Deps) install.Deps
}

// Run executes the Stage CLI without the program name.
func Run(ctx context.Context, args []string, env Env) int {
	env.product = product{service.RoleServer, serverUsage, runServerCommand, install.OSDeps}
	return execute(ctx, args, env)
}

// RunWorker executes the worker and shared agent CLI.
func RunWorker(ctx context.Context, args []string, env Env, worker func(context.Context, Env, []string) error) int {
	env.product = product{service.RoleWorker, workerUsage, func(ctx context.Context, env Env, args []string) error {
		if args[0] != "worker" {
			return Usagef("%s requires a full Stage installation (scripts/install.sh)", args[0])
		}
		sub := args[1:]
		if len(sub) > 0 {
			switch sub[0] {
			case "service":
				return runRoleService(ctx, env, sub[1:], service.RoleWorker)
			case "harness":
				return runWorkerHarness(ctx, env, sub[1:])
			case "-h", "--help", "help":
				fmt.Fprint(env.Stdout, env.Usage())
				return nil
			}
		}
		return worker(ctx, env, sub)
	}, install.WorkerOSDeps}
	env.Schema = 0
	return execute(ctx, args, env)
}

func runServerCommand(ctx context.Context, env Env, args []string) error {
	switch args[0] {
	case "worker":
		return Usagef("worker commands require Stage Worker (scripts/install-worker.sh)")
	case "harness":
		return runHarness(ctx, env, args[1:])
	case "service":
		return runService(ctx, env, args[1:])
	case "machine", "machines":
		return runMachine(ctx, env, args[1:])
	default:
		return Usagef("%s is handled by the Stage server entry point", args[0])
	}
}

func execute(ctx context.Context, args []string, env Env) int {
	err := run(ctx, args, env)
	var u UsageError
	var x ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &x):
		return x.Code
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &u):
		fail(env.stderr(), "%s", u.msg)
		if u.missing && checksNewerServer(args) {
			c := newCmd(env, "check")
			c.url = urlFlag(args)
			ops := c.ops()
			if g, h := newerServerGap(ctx, ops); !g.empty() {
				warnNewerServer(env.stderr(), env.CLIName(), ops.Client.BaseURL, g, h)
				return 2
			}
		}
		fmt.Fprintf(env.Stderr, "\n%s", env.Usage())
		return 2
	case errors.Is(err, errTimeout):
		return 3
	default:
		fail(env.stderr(), "%s", err)
		var apiErr *client.Error
		if errors.As(err, &apiErr) && apiErr.Code == "authentication_required" {
			fmt.Fprintln(env.Stderr, "For the CLI, run stage auth login and pass --human. For agents, use the private agent socket or a configured agent credential.")
		}
		if errors.As(err, &apiErr) {
			if hint := teamHint(apiErr.Code); hint != "" {
				fmt.Fprintln(env.Stderr, hint)
			}
		}
		return 1
	}
}

func (e Env) Usage() string {
	return e.product.usage + agentUsage
}

const serverUsage = `stage: stage server and agent CLI

Usage:
  stage serve [--listen ADDR]...      run the server (also: stage with no args); ADDR host:port,
                                      unix:/abs/path.sock or unix (private default socket); repeat or
                                      comma-separate for several (env STAGE_LISTEN, default 127.0.0.1:7380)
  stage serve --multi-user           enable shared access for this server (env STAGE_MULTI_USER=1)
  stage serve --managed               run as the per-user service (what "stage service" registers):
                                      config from service.env only, default data dir, unix required
  stage db copy --from PATH --to URL  copy a stopped server's SQLite stage.db into an empty Postgres
                                      database and verify it (Docker image only; stage db help)
  stage db invalidate-access         clear restored sessions and account links before startup
                                      (set STAGE_DATA_DIR explicitly; see stage db help)
  stage harness [list]                the harnesses this server knows, its machine profile, and which
                                      ones can run here
  stage harness KIND [status]         KIND's connection setup on the server: state, settings, actions
  stage harness KIND set FIELD=VALUE... [--reset FIELD]...
                                      save connection settings
  stage harness KIND run ACTION [FIELD=VALUE...]
                                      run a setup action offered by KIND's status
  stage harness KIND disconnect       forget KIND's connection credentials (tasks stay)
  stage machine [ls]                  the machines that run harnesses: kind, status, connections
  stage machine pair [--label L]      a one-time code (10 min) and the stage worker join command
                                      that adds a machine; needs STAGE_PUBLIC_URL on the server
  stage machine key add [--label L] [--expires DUR|TIME] [--max-uses N] [--update-policy P] [--out FILE]
                                      a reusable enrollment key for unattended workers (init scripts,
                                      container start commands); shown once; needs STAGE_PUBLIC_URL
  stage machine key ls | rm ID        list or revoke enrollment keys
  stage machine rename ID LABEL
  stage machine rm ID                 remove a remote machine: revokes its token, keeps its
                                      connections as history (the local machine stays)
  stage machine ping ID               a round trip through the machine's worker channel
  stage machine update ID [--to VERSION|SHA] [--check]
                                      ask a remote machine's worker to update itself: to the main
                                      server's build by default, or a release (stable worker) or a
                                      commit of main (Stage Dev worker); --check runs mise run check
  stage machine policy ID off|notify|auto
                                      a remote machine's update policy: auto updates a worker that is
                                      behind the main server when it connects (new machines: auto)
  stage version [--json]              this binary: version, identity, commit, API version, schema, engines,
                                      and its installation (mode, location) when installed
  stage licenses                      the licenses of the third-party software in Stage
  stage update [--check] [--version X] [--from DIR]
                                      install the latest stable release (or X) in this installation's
                                      mode; restarts the service and desktop as needed (docs/install.md)
  stage uninstall                     remove this installation; keeps data, config, logs and backups
  stage install --from DIR [--headless|--desktop] [--cli-name NAME] [--no-service]
                                      install a downloaded, verified release (run by scripts/install.sh
                                      and stage update with the release's own CLI)
                                      install commands take --json; exit 0 ok, 1 failed, 3 another
                                      install running, 7 unsupported/collision, 10 network, 11 failed
                                      verification, 12 rolled back, 13 failed and kept (see docs)
  stage service start [--exe PATH] [--wait 30s] [--no-login-startup]
                                      register/update the per-user service (systemd --user, launchd)
                                      and start it; waits for readiness; never restarts a running one;
                                      the first registration turns login startup on
  stage service restart [--exe PATH] [--wait 150s] [--no-login-startup]
  stage service stop|uninstall [--wait 2m]   uninstall keeps data and service.env
  stage service status                service, definition, data dir holder, Stage health, harnesses, problems
  stage service logs [-f] [-n 100]
  stage service trace arm|cancel|show  capture one managed server startup, or print the latest trace
  stage service enable|disable        login startup on/off (does not start or stop it)
  stage service linger on|off         Linux: systemd lingering for your user (loginctl), so user
                                      services start at boot before login and survive logout
                                      service commands take --json; exit 0 ok, 1 failed, 3 wait
                                      expired, 4 not running, 5 data dir in use, 6 no service
                                      manager, 7 invalid config; --url/STAGE_URL do not apply
`

const workerUsage = `stage: worker and agent CLI

Usage:
  stage worker join LINK [--label L]  join this machine to the server in LINK (from stage machine pair)
                                      as a remote worker; writes the worker config and token (0600);
                                      refused (exit 7) while this identity's server service is installed
  stage worker join SERVER_URL --key-file F [--id ID] [--wait DUR]
                                      join with an enrollment key (env STAGE_JOIN_URL,
                                      STAGE_JOIN_KEY_FILE, STAGE_WORKER_ID); safe on every boot: an
                                      already joined worker changes nothing, a removed one rejoins;
                                      --id names the machine across rebuilds (a pod name, an instance id)
  stage worker run [--listen ADDR] [--local-harnesses]
                                      run the worker in the foreground: keep a channel to the server
                                      open, reconnecting, and serve the agent gateway (local /api and
                                      /mcp forwarded to the server) on --listen (repeatable, env
                                      STAGE_WORKER_LISTEN, default and required: unix);
                                      --local-harnesses (env STAGE_LOCAL_HARNESSES=1) lets harnesses
                                      that run as local processes run here, as the
                                      worker service always does (exit 75 worker dir or gateway socket
                                      in use, 78 not joined, invalid config or machine removed)
  stage worker status                 the worker config, the local worker process and what the server
                                      reports (exit 0 online, 1 not online, 4 not joined, 7 revoked)
  stage worker leave [--local]        remove this machine on the server, then delete the worker config
                                      (--local: only delete it here)
  stage worker harness [list] | KIND status|set|run|disconnect [--wait DUR]
                                      this machine's own harness setup, as stage harness, with its machine
                                      token (for boot scripts after join); run --if-disconnected skips a
                                      connected harness; FIELD=@FILE reads a value from a file
  stage worker update [--to VERSION|SHA] [--check]
                                      update this worker's installation: a stable release (default the
                                      latest) or a Stage Dev commit of main built from source (default
                                      main's newest; --check runs mise run check first); recorded in
                                      the worker dir's update.json for the server (install exit codes)
                                      worker commands take --config PATH (env STAGE_WORKER_CONFIG;
                                      default worker/worker.json in the data dir) and --json
  stage worker service start|restart|stop|status|logs|enable|disable|linger|uninstall
                                      the per-user worker service (stage worker run --managed), same
                                      flags and exit codes as stage service; a machine runs the server
                                      service or the worker service under one identity, not both
  stage version [--json]              worker build and installation
  stage licenses                      the licenses of the third-party software in Stage
  stage update [--check] [--version X] [--from DIR]
                                      update this worker installation
  stage install --from DIR [--worker] [--cli-name NAME]
                                      install a verified worker release
  stage uninstall                     remove the worker, keeping data and configuration
`

const agentUsage = `  stage status [--wait DUR]          the server this CLI reaches: version, readiness, harness states
                                      (exit 1 unreachable or API mismatch, 3 --wait timeout)
  stage auth login --email EMAIL     sign in to the selected shared Stage server
  stage auth whoami | logout         show or revoke the saved CLI session for this address
  stage auth teams [accept]          list your teams, or accept a team invitation (link on stdin)
  stage auth agent rotate --out FILE [--target URL] [--team ID]
                                      write a new 30-day agent credential to a private file; on a
                                      Teams server it is bound to one team (--team, else your sole
                                      team); --target may be a private agent socket (unix:///path)
  stage auth agent revoke [--team ID] revoke your agent credential (for that team)
  stage context                       your session, cwd and resolved project
  stage show REF                      the task, tree, schedule, note, project, journal entry or
                                      session a stage link, harness session link or #TASK_ID names
  stage projects ls
  stage projects add --title T
  stage projects edit ID [--title T] [--archived true|false]
  stage models ls --connection ID [--workspace-id ID]
  stage capacity [--project P]        what each machine can take now: busy or not, runs, projects; with a
                                      project, the connection and workspace to create tasks on
  stage workspaces sources --connection ID       how the harness adds workspaces
  stage workspaces add --connection ID --source S [--input JSON|-] [--project P]
                   [--request-id KEY] [--confirm]   ask the harness to add one
  stage action ls TARGET
  stage action run ACTION_ID TARGET [--input JSON|-] [--confirm]
                                      TARGET is --connection ID, --task ID, or --project ID --on-connection ID --workspace-id ID
  stage next [--project P | --all] [--tree ID] [--limit N]
                                      the work you may take, oldest ready first: backlog tasks run by
                                      agent whose needs are completed, unclaimed (default: your
                                      session's project)
  stage next --claim [--shared] [reporter] [--project P | --all] [--tree ID]
                                      take the next ready task: claim it for your session in one atomic
                                      step and print its brief
  stage task ls [--project P] [--state S,..] [--readiness ready|blocked] [-q TEXT] [--finished true|all] [--limit N]
  stage task show ID [--brief]        --brief adds the pickup text: how to reach Stage, the prompt,
                                      accepted handoffs and how to claim or report it from its state
  stage task add --title T [--prompt TEXT|-] [config] [--needs ID,..] [--tree ID]
                   [--run-by stage|agent] [--auto]
                   [--start | --claim [--shared] [reporter]]
                                      --claim: create it and claim it for yourself (prints its brief);
                                      to run work after yours, claim your task then add the next with --needs
  stage task edit ID [config]
                   [--run-by stage|agent] [--auto[=false]]
                                      --auto: Stage picks the machine when it starts, one that has the
                                      project and is not busy
  stage task needs ID [NEED...]       replace a backlog task's needs (none clears them)
  stage task rm|start|stop|dup ID     start launches a new harness session (requires completed
                                      prerequisites); rm only for a task that never started
  stage task pause ID [--now]         pause once the agent's turn ends (--now interrupts it; so does stop)
  stage task resume ID                continue a paused task's session, or withdraw a pending pause
  stage task claim ID [--shared] [reporter]
                                      work a task yourself: Stage marks it running, launches nothing,
                                      prints its brief (prompt, accepted needs, how to report); the claim
                                      is exclusive to your session (--shared lets other sessions claim it)
                                      reporter: [--as LABEL] [--harness NAME] [--session-url URL], who you
                                      are, shown on the task (sent with your harness's name and session id
                                      when omitted and that harness has no Stage connection)
  stage task attach ID [reporter]     list yourself (a subagent or another session) on a claimed task
  stage task details ID [--pr URL [--pr-state S]]... [--branch B] [--commit SHA] [--worktree W]
                   [--link LABEL=URL]... [--replace]
                                      record where the work lives, at any time, finished tasks included:
                                      pull requests (S: draft, open, merged or closed), branch, commit,
                                      worktree and links, added to the recorded ones (--replace: only the
                                      given ones; an empty value clears a field); no flag prints them
  stage task complete ID --summary TEXT|- [--summary-file F] [details] [reporter] [--no-complete] [--request-id KEY]
                                      report a task completed, your own included; completes it unless --no-complete
                                      (claimed, running, done for review, or ended work)
                                      details: [--pr URL [--pr-state S]] [--branch B] [--commit SHA]
                                      [--worktree W] [--link LABEL=URL]..., recorded as task details does
  stage task close ID --reason TEXT|- [reporter] [--request-id KEY]  close a task: the work will not be done
                                      (dependents stay blocked; a person's review holds an agent's close)
  stage task fail ID --reason TEXT|- [details] [reporter] [--request-id KEY]   report a claimed, running or done task failed
  stage task ask ID --question TEXT|- [--option O]... [--wait [--timeout 1h]] [reporter] [--request-id KEY]
                                      ask the user on a claimed task: it needs input until answered.
                                      Stage records questions and answers. Never ask for secrets.
                                      Check stage context for one-time request support.
                                      Prints the question id, or with --wait the answer (exit 3 timeout)
  stage task request-secret ID --attempt N --request-id UUID --key LABEL --purpose TEXT
                                      [--dir DIR -- EXECUTABLE [ARG...]]  public fields only, never a value
  stage task run-with-secret ID --attempt N --ref UUID --dir DIR -- EXECUTABLE [ARG...]
                                      propose a pinned command for fresh approval after ready
  stage task secret-status ID --attempt N --ref UUID [--wait-seconds 0..25]
                                      ref, state and expiry only. Check stage context for support.
                                      Reuse the request UUID only for identical retries.
  stage sudo [--reason TEXT] [--as-me] [--dir DIR] [--wait 100s] -- COMMAND [ARG...]
                                      from a task's session: ask the user to run one exact command on
                                      this machine as root. They approve it and type the password in
                                      Stage. --as-me runs it as the user, for a program that calls sudo
                                      itself (brew, yay, a script). Prints its output and exits with
                                      its code; exit 3: not ended yet, Stage messages the session
  stage sudo status ID [--wait DUR]   state and output of such a command
  stage task release ID               hand a claimed task back unfinished (back to backlog)
  stage task discard-run ID [--no-stop] [--prompt TEXT|-] [--attempt N]   discard a task's run: back to backlog, held until started again
  stage task archive ID [--undo]      archive a standalone task (--undo unarchives)
  stage task wait ID [--until S,..] [--timeout 10m] [--question QID] [--message-after N]
                                      exit 3 on timeout; --question waits for its answer and
                                      --message-after for a new user message (agent-run)
  stage task reopen ID [--revision N] [--request-id KEY]   reopen a completed or closed task, your own included
  stage task requests ID              what the task's session waits on (the user answers in Stage)
  stage task activity ID [--attempt N] [--limit N] [--json]  read recent session activity
  stage task queue ID                 list native queued messages
  stage tree ls [--status active|completed|closed|archived|finished|all] [--all] [--project P]
  stage tree show ID [--brief]        levels, states, needs, readiness; --brief adds the plan for
                                      running it yourself (order, prompts, accepted results)
  stage tree next ID                  the tree's ready members with their briefs (claim one to work it)
  stage tree new --title T [--run-by stage|agent] ID[:NEED,..]...
  stage tree add TREE_ID TASK_ID [--needs ID,..]   a task in another tree moves
  stage tree rm TASK_ID               take a task out of its tree (dependents take its needs)
  stage tree edit ID [--title T] [--run-by stage|agent]
  stage tree start ID                 start every ready member (they launch in the background)
  stage tree pause ID [--now]         start nothing new; running tasks finish (--now interrupts them)
  stage tree resume ID                start work again and continue what the pause interrupted
  stage tree target ID [--machine ID|LABEL|auto] [--harness KIND] [--model M] [--effort E]
                                      change where unstarted members run, one dimension at a time
                                      (others kept where valid; "" = harness default); prints
                                      updated, unchanged and skipped members
  stage tree complete|close ID [--reason TEXT]   finish a tree; members not completed or closed are
                                      closed with it (close takes a reason)
  stage tree reopen ID                reopen a finished tree and the members closed with it
  stage tree archive ID [--undo]      archive (hide) a tree (--undo unarchives)
  stage tree rm-tree ID               delete a tree and its tasks (none started)
  stage tree dissolve ID              detach every task (needs go) and archive the tree
  stage schedule ls [--project P]
  stage schedule show ID
  stage schedule add --title T [--prompt TEXT] --cron CRON --tz ZONE [config] [--paused] [--run-by stage|agent]
  stage schedule edit ID [config] [--cron CRON] [--tz ZONE] [--run-by stage|agent]
  stage schedule rm|run|pause|resume ID
  stage schedule preview --cron CRON --tz ZONE
  stage note ls [--status open|archived|all] [--project P] [--task ID] [--q TEXT] [--unticked]
  stage note show ID [--raw]          a note's text and numbered checklist; --raw: the markdown only
  stage note add --title T [--body TEXT|-] [--body-file F|-] [--project ID] [--task ID] [--pin]
                 [--visibility team|private]
                                      a note is markdown for the user ("- [ ] step" lines are ticked
                                      in Stage); nothing runs it and it never holds a task back
  stage note append ID TEXT|- | --body-file F
  stage note edit ID [--title T] [--replace OLD --with NEW]... [--project ID | --no-project]
                 [--task ID | --no-task]
                                      each OLD must be in the note exactly once
  stage note edit ID --body TEXT|- | --body-file F --revision N
                                      replace the whole text you read at revision N (note show)
  stage note tick|untick ID ITEM...   by item number from note show
  stage note pin|unpin|archive|restore|rm ID
  stage tools [NAME] [--profile runner]
                                      the agent tools (MCP tools); NAME: its description and input schema
  stage call TOOL [JSON|-]            run one agent tool with JSON arguments (- reads stdin); prints
                                      its result as JSON, exactly as over MCP (exit 1 tool error); a tool
                                      this CLI lacks runs on the server's MCP endpoint
  stage mcp [--profile runner]        the agent tools over stdio MCP; runner lists only the tools for
                                      working tasks (find, claim, journal, notes, ask, wait, report)
` + setupUsage + `  stage guide [TOPIC|--all]           agent workflow guide: the basics, then TOPIC: plan, work, tree,
                                      control, notes, machines, journal or secrets

Config: --connection ID --workspace-id ID from projects ls (optional --project P)
        --workspace-id "" clears the workspace on a backlog task.
        Planning backlog: --project P (no harness: any agent can claim it; start needs
        --connection and --workspace-id). Edit: --no-connection removes the harness.
        --execution-config JSON (models ls shows the choices,
        including launch options such as a worktree, its base ref or branch)
        --prompt-file PATH --image PATH...
Journal: task add accepts --initial-note TEXT; schedules accept --notes TEXT.
Trees: joining a tree without --needs makes a parallel root; --needs ID runs it after
       that task (joining its tree); tasks that need the same task run in parallel.
Run by: a tree is run by Stage (default: roots wait for a start, other members launch once
        their needs are completed) or by an agent (Stage launches none on its own; members
        whose needs are completed read ready to claim). Members follow their tree
        (tree edit --run-by); task --run-by applies to a standalone task.
  stage task|tree journal ID [list] [--kind notes|events|all] [--category C] [--q TEXT]
                            [--task ID (tree only)] [--cursor CURSOR] [--limit N]
  stage task|tree journal ID add --text TEXT [--category C] [--request-id KEY] [--source-task ID]
  stage task|tree journal ID get ENTRY_ID
Global: --url URL (env STAGE_URL; unix:///abs/path.sock for a socket; default: the private default
        socket when a server owns it, else http://127.0.0.1:7380) --json
Shared: --human uses the saved CLI session for the selected address.
        Agents can set STAGE_AGENT_URL and STAGE_AGENT_CREDENTIAL_FILE (a team-bound credential
        uses its own address when none is selected, including a private agent socket).
Teams:  --team ID (env STAGE_TEAM_ID) selects a team per invocation; nothing is saved on the
        server. People: flag, else env, else the sole team. Agents act only in their credential's
        team (a different --team is refused) or, on an agent socket, the machine's team.
        stage auth teams [--json] lists yours; stage auth teams accept reads an invitation link
        from stdin.
Caller: context, creation, journal, secret requests, sudo, claims and reports accept --caller-connection ID --caller-session ID,
        else read STAGE_CALLER_SESSION=<connectionId>:<externalSessionId>, else the harness's session
        variable (stage mcp too) on its connection on this machine. Harness MCP metadata and the
        Stage-Caller-Session header on HTTP MCP name the caller per call.
References: --target-connection ID --target-session ID names a scoped session.
Creator filter: task ls --origin-connection ID --origin-session ID.
`

// cmd holds a command's parsed global flags.
type cmd struct {
	env   Env
	fs    *flag.FlagSet
	url   string
	json  bool
	human bool
	pos   []string
	// teamFlag is --team on commands that select a team; teamID is the
	// parsed selection (flag, else STAGE_TEAM_ID; zero: none).
	teamFlag *string
	teamID   int64
}

func newCmd(env Env, name string) *cmd {
	c := &cmd{env: env, fs: flag.NewFlagSet(name, flag.ContinueOnError)}
	c.fs.SetOutput(io.Discard)
	c.fs.StringVar(&c.url, "url", "", "server URL")
	c.fs.BoolVar(&c.json, "json", false, "JSON output")
	group, _, _ := strings.Cut(name, " ")
	switch group {
	case "auth", "setup", "mcp", "call", "tools", "context":
	default:
		c.fs.BoolVar(&c.human, "human", false, "use the saved human CLI session for this address")
	}
	switch group {
	case "auth", "setup", "status", "service", "install", "update", "uninstall", "version", "worker", "check":
	default:
		c.teamFlag = c.fs.String("team", "", "Teams v1 team ID (env "+TeamEnv+")")
	}
	return c
}

// sessionFlags keeps the external ID and its connection together.
func (c *cmd) sessionFlags(prefix string) func() (*contract.SessionRef, error) {
	var ref contract.SessionRef
	c.fs.Int64Var(&ref.ConnectionID, prefix+"-connection", 0, "Stage harness connection ID")
	c.fs.StringVar(&ref.ExternalSessionID, prefix+"-session", "", "external session ID")
	return func() (*contract.SessionRef, error) {
		if !c.set(prefix+"-connection") && !c.set(prefix+"-session") {
			return nil, nil
		}
		if ref.ConnectionID <= 0 || strings.TrimSpace(ref.ExternalSessionID) == "" {
			return nil, Usagef("supply --%s-connection and --%s-session together", prefix, prefix)
		}
		return &ref, nil
	}
}

// parse parses flags interspersed with positional args. A markdown list line
// ("- [ ] step") is text: no flag starts with a space.
func (c *cmd) parse(args []string) error {
	for {
		if err := c.fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				fmt.Fprint(c.env.Stdout, c.env.Usage())
				return err
			}
			rest := c.fs.Args()
			if at := len(args) - len(rest) - 1; at >= 0 && strings.HasPrefix(args[at], "- ") {
				c.pos = append(c.pos, args[at])
				args = rest
				continue
			}
			if strings.HasPrefix(err.Error(), "flag provided but not defined") {
				return missingf("%s: %v", c.fs.Name(), err)
			}
			return Usagef("%s: %v", c.fs.Name(), err)
		}
		rest := c.fs.Args()
		if len(rest) == 0 {
			return c.parseTeam()
		}
		c.pos = append(c.pos, rest[0])
		args = rest[1:]
	}
}

func (c *cmd) set(name string) bool {
	found := false
	c.fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

func (c *cmd) ops() *agenttools.Ops {
	return &agenttools.Ops{Client: c.apiClient(), Caller: c.env.Caller, HarnessEnv: c.env.Getenv, LocalFiles: true, CLI: c.env.CLIName()}
}

// out prints v as JSON (--json) or with human.
func (c *cmd) out(v any, human func(io.Writer)) error {
	if c.json {
		enc := json.NewEncoder(c.env.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	human(c.env.Output())
	return nil
}

func run(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stdout, env.Usage())
		return nil
	}
	sub := args[1:]
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(env.Stdout, env.Usage())
		return nil
	case "guide":
		return runGuide(env, sub)
	case "skill":
		return runSkill(env, sub)
	case "context":
		return runContext(ctx, env, sub)
	case "status":
		return runStatus(ctx, env, sub)
	case "auth":
		return runAuth(ctx, env, sub)
	case "worker", "service", "machine", "machines", "harness", "serve", "db", "owner":
		return env.product.commands(ctx, env, args)
	case "version":
		return runVersion(env, sub)
	case "licenses":
		return runLicenses(env, sub)
	case "install":
		return runInstall(ctx, env, sub)
	case "update":
		return RunUpdate(ctx, env, sub)
	case "uninstall":
		return runUninstall(ctx, env, sub)
	case "show":
		return runShow(ctx, env, sub)
	case "projects":
		return runProjects(ctx, env, sub)
	case "capacity":
		return runCapacity(ctx, env, sub)
	case "models":
		return runModels(ctx, env, sub)
	case "workspaces", "workspace":
		return runWorkspaces(ctx, env, sub)
	case "action":
		return runAction(ctx, env, sub)
	case "task", "tasks":
		return runTask(ctx, env, sub)
	case "schedule", "schedules":
		return runSchedule(ctx, env, sub)
	case "tree", "trees":
		return runTree(ctx, env, sub)
	case "note", "notes":
		return runNote(ctx, env, sub)
	case "sudo":
		return runSudo(ctx, env, sub)
	case "next":
		return runNext(ctx, env, sub)
	case "mcp":
		return runMCP(ctx, env, sub)
	case "tools":
		return runTools(ctx, env, sub)
	case "call":
		return runCall(ctx, env, sub)
	case "setup":
		return runSetup(ctx, env, sub)
	}
	return missingf("unknown command %q", args[0])
}

func verb(args []string, def string) (string, []string) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return def, args
	}
	return args[0], args[1:]
}

func runContext(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "context")
	var a agenttools.CallerArgs
	caller := c.sessionFlags("caller")
	c.fs.StringVar(&a.Cwd, "cwd", "", "working directory")
	if err := c.parse(args); err != nil {
		return err
	}
	var err error
	a.CallerSession, err = caller()
	if err != nil {
		return err
	}
	res, err := c.ops().Context(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) { printContext(w, res) })
}

func runShow(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "show")
	target := c.sessionFlags("target")
	if err := c.parse(args); err != nil {
		return err
	}
	ref, err := target()
	if err != nil {
		return err
	}
	a := agenttools.RefArgs{Session: ref}
	switch {
	case len(c.pos) == 1 && ref == nil:
		a.Ref = c.pos[0]
	case len(c.pos) == 0 && ref != nil:
	default:
		return Usagef("show: pass one reference or --target-connection and --target-session")
	}
	res, err := c.ops().ReadRef(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) { printRef(w, res) })
}

func runModels(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	if v != "ls" {
		return missingf("models %s: unknown", v)
	}
	c := newCmd(env, "models ls")
	var a agenttools.ModelsArgs
	var workspace string
	retireDestinationFlag(c, "project")
	c.fs.Int64Var(&a.ConnectionID, "connection", 0, "show this connection’s capabilities")
	c.fs.StringVar(&workspace, "workspace-id", "", "exact workspace ID from projects ls")
	retireDestinationFlag(c, "binding")
	if err := c.parse(rest); err != nil {
		return err
	}
	a.WorkspaceID = strFlag(c, "workspace-id", workspace)
	res, err := c.ops().ListModels(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) {
		if res.Capabilities != nil {
			printCapabilities(w, *res.Capabilities)
		}
	})
}

func runCapacity(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "capacity")
	var a agenttools.CapacityArgs
	c.fs.StringVar(&a.Project, "project", "", "project id or title")
	if err := c.parse(args); err != nil {
		return err
	}
	if len(c.pos) > 0 {
		return missingf("capacity %s: unknown", c.pos[0])
	}
	res, err := c.ops().Capacity(ctx, a)
	if err != nil {
		return err
	}
	return c.out(res, func(w io.Writer) { printCapacity(w, res) })
}

func runMCP(ctx context.Context, env Env, args []string) error {
	c := newCmd(env, "mcp")
	var profile string
	c.fs.StringVar(&profile, "profile", "", "tool profile: full (default) or runner")
	if err := c.parse(args); err != nil {
		return err
	}
	p, err := agenttools.ParseProfile(profile)
	if err != nil {
		return Usagef("mcp: %v", err)
	}
	// A stdio MCP process may serve several sessions: callers come per call
	// (harness metadata or callerSession), never from STAGE_CALLER_SESSION.
	// A harness session variable (T3CODE_THREAD_ID) in its environment, set
	// by the harness for the agent that spawned it, is the fallback.
	ops := c.ops()
	ops.Caller = agentctx.Caller{}
	ops.Client = ops.Client.AsToolTransport()
	ops.Profile = p
	return agenttools.NewServer(ops).Run(ctx, &mcp.StdioTransport{})
}
