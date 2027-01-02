package workercli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/cli"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/elevate"
	"github.com/flexdinesh/stage/server/internal/harness"
	"github.com/flexdinesh/stage/server/internal/harnesses"
	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/listen"
	"github.com/flexdinesh/stage/server/internal/logfile"
	"github.com/flexdinesh/stage/server/internal/machine"
	"github.com/flexdinesh/stage/server/internal/packages"
	"github.com/flexdinesh/stage/server/internal/remote"
	"github.com/flexdinesh/stage/server/internal/service"
	"github.com/flexdinesh/stage/server/internal/toolpath"
	"github.com/flexdinesh/stage/server/internal/worker"
	"github.com/flexdinesh/stage/server/internal/workerchan"
	"github.com/flexdinesh/stage/server/internal/workersetup"
)

// Run selects the worker command and shared agent commands.
func Run(ctx context.Context, args []string, env cli.Env) int {
	return cli.RunWorker(ctx, args, env, runWorker)
}

// runWorker is `stage worker join|run|status|leave|update|harness|service`:
// this machine as a remote worker of a Stage server (docs/runtime.md
// "Worker process"). Worker commands act on the local worker config, never
// on --url/STAGE_URL.
func runWorker(ctx context.Context, env cli.Env, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		return cli.Usagef("worker: want join|run|status|leave|update|harness|service")
	}
	verb, rest := args[0], args[1:]
	switch verb {
	case "join", "run", "status", "leave", "update":
	default:
		return cli.Usagef("worker %s: unknown (want join, run, status, leave, update, harness or service)", verb)
	}
	fs := flag.NewFlagSet("worker "+verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cfgFlag := fs.String("config", "", "worker config file (env "+config.WorkerConfigEnv+"; default worker/worker.json in the data dir)")
	asJSON := fs.Bool("json", false, "JSON output")
	var label, keyFile, workerID string
	var joinWait time.Duration
	var managed, local, localHarnesses, check, detached bool
	var to string
	var listenFlags cli.ListFlag
	switch verb {
	case "join":
		fs.StringVar(&label, "label", "", "name this machine suggests (default: its host name)")
		fs.StringVar(&keyFile, "key-file", "", "join SERVER_URL with the enrollment key in this file (env "+joinKeyFileEnv+")")
		fs.StringVar(&workerID, "id", "", "stable identity that names this machine across rebuilds, such as a pod name or cloud instance id (env "+workerIDEnv+")")
		fs.DurationVar(&joinWait, "wait", defaultJoinWait, "with --key-file: how long to retry while another worker with this identity is still connected")
	case "run":
		fs.BoolVar(&managed, "managed", false, "run as the worker service (`stage worker service`): config path and gateway listeners from worker.env only")
		fs.Var(&listenFlags, "listen", "agent gateway listen address (repeatable or a comma list; env "+config.WorkerListenEnv+"; default and required: unix)")
		fs.BoolVar(&localHarnesses, "local-harnesses", false, "let harnesses that run as local processes run on this machine (the worker service always may; a container never); also "+harness.LocalHarnessesEnv+"=1")
	case "update":
		fs.StringVar(&to, "to", "", "install this release version (stable) or 40-hex commit of main (Stage Dev); default the latest")
		fs.BoolVar(&check, "check", false, "Stage Dev: run mise run check before building")
		fs.BoolVar(&detached, "detached", false, "started by the worker for the main server (records update.log's tail)")
	case "leave":
		fs.BoolVar(&local, "local", false, "only delete the local worker config (the server is unreachable or already removed the machine)")
	}
	// The pairing and enrollment commands put the URL before the flags.
	// FlagSet stops at the first positional argument.
	var target []string
	if verb == "join" && len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		target, rest = rest[:1:1], rest[1:]
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(env.Stdout, env.Usage())
			return err
		}
		return cli.Usagef("worker %s: %v", verb, err)
	}
	pos := append(target, fs.Args()...)
	var join worker.JoinOptions
	if verb == "join" {
		var err error
		if join, err = joinOptions(env, pos, keyFile, workerID, label, joinWait); err != nil {
			return err
		}
	} else if len(pos) > 0 {
		return cli.Usagef("worker %s: unexpected argument %q", verb, pos[0])
	}
	if verb == "run" {
		if managed && *cfgFlag != "" {
			return cli.Usagef("worker run: --managed takes the worker config from worker.env (%s); drop --config", config.WorkerConfigEnv)
		}
		if managed && len(listenFlags) > 0 {
			return cli.Usagef("worker run: --managed takes the gateway listeners from worker.env (%s); drop --listen", config.WorkerListenEnv)
		}
		return runWorkerRun(ctx, env, *cfgFlag, managed, localHarnesses, strings.Join(listenFlags, ","))
	}
	path, err := worker.ResolveConfigPath(*cfgFlag, env.Getenv)
	if err != nil {
		return err
	}
	out := func(v any, human func(io.Writer)) error {
		if *asJSON {
			return cli.WriteJSON(env.Stdout, v)
		}
		human(env.Output())
		return nil
	}
	switch verb {
	case "update":
		return runWorkerUpdate(ctx, env, path, to, check, detached)
	case "join":
		// One role per identity: refuse before spending the one-time code.
		if err := service.New(env.ServiceDeps(service.RoleWorker)).RoleConflict(ctx); err != nil {
			var se *service.Error
			if !errors.As(err, &se) {
				return err
			}
			env.PrintFailure(se.Msg, se.Fix)
			return cli.CodeErr(se.Code)
		}
		join.ConfigPath = path
		c, err := worker.JoinMachine(ctx, join)
		if err != nil {
			return err
		}
		if worker.Unencrypted(c.URL) {
			env.WarnStderr(unencryptedWarning)
		}
		return out(map[string]any{"machineId": c.MachineID, "label": c.Label, "url": c.URL, "config": path, "restored": c.Restored,
			"rotated": c.Rotated, "alreadyJoined": c.AlreadyJoined, "unverified": c.Unverified}, func(w io.Writer) {
			name := env.CLIName()
			switch {
			case c.AlreadyJoined && c.Unverified:
				cli.Warn(w, "Already joined %s as machine %d (%s); the server did not answer, so the token is unchecked", c.URL, c.MachineID, c.Label)
			case c.AlreadyJoined:
				cli.Success(w, "Already joined %s as machine %d (%s)", c.URL, c.MachineID, c.Label)
				// The code was not used: one worker is one team registration.
				cli.KV(w, "another team", "run a separate worker under another OS account (docs/runtime.md \"One device, several teams\")")
			case c.Rotated:
				cli.Success(w, "Rejoined %s as machine %d (%s) %s", c.URL, c.MachineID, c.Label, cli.Dim("(new token; its connections stay)"))
			case c.Restored:
				cli.Success(w, "Rejoined %s as machine %d (%s) %s", c.URL, c.MachineID, c.Label, cli.Dim("(its tasks come back; reconnect its harnesses to revive their connections)"))
			default:
				cli.Success(w, "Joined %s as machine %d (%s)", c.URL, c.MachineID, c.Label)
			}
			cli.KV(w, "config", "%s", path)
			cli.NextSteps(w,
				cli.Step{Cmd: name + " worker service start", Why: "run in the background, restarted by the OS"},
				cli.Step{Cmd: name + " worker run", Why: "run in the foreground"})
		})
	case "status":
		st, code := worker.ReadStatus(ctx, path, nil)
		if *asJSON {
			if err := cli.WriteJSON(env.Stdout, st); err != nil {
				return err
			}
		} else {
			printWorkerStatus(env.Output(), st, env.CLIName())
		}
		return cli.CodeErr(code)
	default: // leave
		res, err := worker.Leave(ctx, worker.LeaveOptions{ConfigPath: path, Local: local,
			AgentFiles: agentfiles.New(env.InstallDeps().Home, worker.Dir(path), env.Getenv, nil)})
		if err != nil {
			return err
		}
		svc := workerServiceInstalled(ctx, env)
		return out(map[string]any{"removed": res.Removed, "alreadyRemoved": res.AlreadyRemoved, "running": res.Running, "serviceInstalled": svc, "config": path, "kept": append([]string{}, res.Kept...)}, func(w io.Writer) {
			name := env.CLIName()
			switch {
			case res.Removed:
				cli.Success(w, "Left %s: machine %d removed there", res.Config.URL, res.Config.MachineID)
				cli.KV(w, "deleted", "%s", path)
			case res.AlreadyRemoved:
				cli.Success(w, "The server had already removed machine %d", res.Config.MachineID)
				cli.KV(w, "deleted", "%s", path)
			default:
				cli.Warn(w, "Deleted %s, but the server still lists machine %d", path, res.Config.MachineID)
				cli.FixLine(w, fmt.Sprintf("remove machine %d in Machines on the server", res.Config.MachineID))
			}
			if len(res.Kept) > 0 {
				cli.Warn(w, "Kept shared instructions files that changed: %s", strings.Join(res.Kept, ", "))
			}
			if res.Running {
				cli.Warn(w, "A worker process still runs here; it stops at its next request (its token is revoked)")
			}
			if svc {
				cli.Warn(w, "The worker service is still installed: %s", cli.CmdText(name+" worker service uninstall"))
			}
		})
	}
}

// unencryptedWarning is join's and status's line for worker.Unencrypted.
const unencryptedWarning = "This connection is not encrypted. Anyone on the network path can take over this worker. Use https."

// Unattended join (ADR 0034): environment for an init script or a
// container's start command.
const (
	joinURLEnv     = "STAGE_JOIN_URL"
	joinKeyFileEnv = "STAGE_JOIN_KEY_FILE"
	workerIDEnv    = "STAGE_WORKER_ID"
	// defaultJoinWait covers a crashed worker's channel timing out (45s of
	// silence, checked every 15s) with room to spare.
	defaultJoinWait = 90 * time.Second
)

// joinOptions is `stage worker join [LINK|SERVER_URL] [--key-file F]
// [--id ID] [--label L] [--wait D]`: a pairing link, or a server URL
// (STAGE_JOIN_URL) with an enrollment key read from a file
// (STAGE_JOIN_KEY_FILE). The key never travels in argv.
func joinOptions(env cli.Env, pos []string, keyFile, id, label string, wait time.Duration) (worker.JoinOptions, error) {
	if len(pos) > 1 {
		return worker.JoinOptions{}, cli.Usagef("worker join: want one pairing link or server URL")
	}
	target := env.Getenv(joinURLEnv)
	if len(pos) == 1 {
		target = pos[0]
	}
	if keyFile == "" {
		keyFile = env.Getenv(joinKeyFileEnv)
	}
	if id == "" {
		id = env.Getenv(workerIDEnv)
	}
	if target == "" {
		return worker.JoinOptions{}, cli.Usagef("worker join: want a pairing link, or a server URL with --key-file (or %s and %s)", joinURLEnv, joinKeyFileEnv)
	}
	o := worker.JoinOptions{Label: label, ID: strings.TrimSpace(id)}
	if keyFile == "" {
		o.Link = target
		return o, nil
	}
	if strings.Contains(target, "#") {
		return worker.JoinOptions{}, cli.Usagef("worker join: --key-file joins a server URL, not a pairing link")
	}
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return worker.JoinOptions{}, fmt.Errorf("enrollment key: %w", err)
	}
	o.URL, o.Key, o.Wait = target, strings.TrimSpace(string(b)), wait
	if o.Key == "" {
		return worker.JoinOptions{}, fmt.Errorf("enrollment key: %s is empty", keyFile)
	}
	return o, nil
}

// workerServiceInstalled reports whether the worker service's definition
// exists (best effort; false when the manager is unavailable).
func workerServiceInstalled(ctx context.Context, env cli.Env) bool {
	st, _ := service.New(env.ServiceDeps(service.RoleWorker)).Status(ctx)
	return st.Definition.Present
}

// workerHost is what `stage worker run` serves: this machine's connection
// setup and adapters once the main server is reachable, and its fs and
// process work (machine.LocalOps), over the worker channel. harnessEnv is
// the machine's harness environment; credentials stay in the worker dir
// of configPath. tools finds harness CLIs through the process environment's
// HOME, PATH and login shell even when harnessEnv is worker.env alone.
func workerHost(profile harness.Profile, harnessEnv func(string) string, tools toolpath.Tools, elevated elevate.Host, configPath, cli string, logger *slog.Logger) func(int64, string, workerchan.Upcall) (worker.Host, func(context.Context) (bool, error)) {
	return func(machineID int64, identity string, call workerchan.Upcall) (worker.Host, func(context.Context) (bool, error)) {
		h := remote.NewHost(machine.NewLocal(machineID, profile, machine.LocalOps{}))
		h.Elevated = elevated
		setup := workersetup.Attach(workersetup.Options{
			Host:   h,
			Ports:  workersetup.Ports{Call: call, Creds: worker.NewCredentialStore(configPath, harnesses.LegacySecrets()...)},
			Getenv: harnessEnv,
			Tools:  tools,
			// The worker dir of configPath (beside its credentials).
			StateDir:      worker.Dir(configPath),
			Logger:        logger,
			CacheIdentity: identity,
			CLI:           cli,
		})
		return h, func(ctx context.Context) (bool, error) {
			err := setup.Restore(ctx)
			if errors.Is(err, workersetup.ErrNoCache) {
				return false, nil
			}
			return err == nil, err
		}
	}
}

// runWorkerRun is `stage worker run [--managed] [--listen ADDR]
// [--local-harnesses]`. Exit: 0
// on SIGINT or SIGTERM, 75 when another worker holds the worker dir or
// another process holds a gateway socket, 78 when not joined, the config
// is invalid or the machine was removed, 1 otherwise. A managed
// worker on macOS exits 0 instead of 75 and 78 (launchd cannot exclude exit
// codes from KeepAlive).
func runWorkerRun(ctx context.Context, env cli.Env, cfgFlag string, managed, localHarnesses bool, listenFlag string) error {
	goos := runtime.GOOS
	logger := slog.New(slog.NewTextHandler(env.Stderr, nil))
	opts := worker.RunOptions{Logger: logger, Managed: managed, Getenv: env.Getenv}
	var err error
	listenList := listenFlag
	// A foreground worker takes its harness settings from its environment;
	// the worker service only from worker.env.
	harnessEnv := env.Getenv
	if managed {
		opts.Manager, opts.Service = service.ManagerKind(goos), service.NameFor(goos, service.RoleWorker)
		var vals map[string]string
		opts.ConfigPath, vals, err = managedWorkerConfig(env.Getenv, goos)
		listenList = vals[config.WorkerListenEnv]
		harnessEnv = func(k string) string {
			if k == "STAGE_ENV" {
				return env.Getenv(k)
			}
			return vals[k]
		}
		// The gateway socket is the identity default data dir's, like the
		// managed server's: STAGE_DATA_DIR in the inherited environment is
		// ignored.
		opts.Getenv = func(k string) string {
			if k == "STAGE_DATA_DIR" {
				return ""
			}
			return env.Getenv(k)
		}
		if err == nil && goos == "darwin" {
			if l := managedWorkerLog(env.Getenv, env.Stderr); l != nil {
				opts.Logger, logger = l, l
			}
		}
	} else {
		opts.ConfigPath, err = worker.ResolveConfigPath(cfgFlag, env.Getenv)
		if listenList == "" {
			listenList = env.Getenv(config.WorkerListenEnv)
		}
	}
	if err == nil {
		if opts.Listen, err = config.ParseWorkerListen(listenList); err != nil {
			err = config.Invalid(err)
		}
	}
	if err == nil {
		// The worker service always hosts local harnesses; a foreground
		// worker only when asked (flag or env); a container never.
		profile := harness.ResolveProfile(managed, localHarnesses, env.Getenv)
		onOff := "off"
		if profile.LocalProcesses {
			onOff = "on"
		}
		opts.Logger.Info("machine profile", "profile", profile.Kind, "localHarnesses", onOff)
		tools := &toolpath.Resolver{Getenv: env.Getenv}
		opts.Consumer = harnessEnv(config.WorkerConsumerEnv)
		if opts.Consumer != "" {
			opts.Harnesses = harnesses.Registry()
		}
		elevated := elevate.ForProfile(profile, tools.PATH)
		opts.Busy = elevated.Busy
		opts.ScopedHost = workerHost(profile, harnessEnv, tools, elevated, opts.ConfigPath, env.CLIName(), opts.Logger)
		opts.Updater = workerUpdater(env, tools, opts.ConfigPath, managed)
		onPath := func(command string) bool {
			_, err := tools.LookPath(command)
			return err == nil
		}
		opts.Skill = install.Skill(env.InstallDeps(), env.Executable, onPath)
		opts.AgentFiles = agentfiles.New(env.InstallDeps().Home, worker.Dir(opts.ConfigPath), env.Getenv, onPath)
		opts.Packages = (&packages.Machine{Packages: harnesses.Packages(), Tools: tools}).List
		opts.CLIName = env.CLIName()
		err = worker.Run(ctx, opts)
	}
	if err == nil {
		return nil
	}
	var le *worker.LockedError
	var ie *config.InvalidError
	var ue *listen.InUseError
	code := 1
	switch {
	case errors.As(err, &le), errors.As(err, &ue):
		code = service.ExitConflict
	case errors.As(err, &ie):
		code = service.ExitConfig
	}
	logger.Error("worker", "err", err, "exit", code)
	if managed && goos == "darwin" && code != 1 {
		code = 0
	}
	return cli.ExitError{Code: code}
}

// managedWorkerConfig is the worker service's config path and worker.env
// (gateway listen list, harness settings; the shell environment is never
// used).
func managedWorkerConfig(getenv func(string) string, goos string) (string, map[string]string, error) {
	envPath, err := config.WorkerEnvPath(getenv, goos)
	if err != nil {
		return "", nil, config.Invalid(err)
	}
	vals, err := config.ReadWorkerEnv(envPath, harnesses.Env())
	if err != nil {
		return "", nil, config.Invalid(err)
	}
	p, err := worker.ManagedConfigPath(getenv, goos, vals)
	if err != nil {
		return "", nil, config.Invalid(err)
	}
	return p, vals, nil
}

// managedWorkerLog (macOS) logs to ~/Library/Logs/<id>/worker.log, rotated,
// and trims launchd's stderr file past 1 MiB. nil: keep stderr.
func managedWorkerLog(getenv func(string) string, stderr io.Writer) *slog.Logger {
	dir := config.ServiceLogDir(getenv, "darwin")
	if dir == "" {
		return nil
	}
	if f, ok := stderr.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode().IsRegular() && st.Size() > 1<<20 {
			if f.Truncate(0) == nil {
				_, _ = f.Seek(0, 0)
			}
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	r, err := logfile.Open(filepath.Join(dir, service.LogFileName(service.RoleWorker)), logfile.DefaultMaxBytes, logfile.DefaultKeep)
	if err != nil {
		return nil
	}
	return slog.New(slog.NewTextHandler(r, nil))
}

func printWorkerStatus(w io.Writer, st worker.Status, name string) {
	c := st.Config
	if !c.Joined {
		t := cli.ToneWarn
		if c.Error != "" {
			t = cli.ToneBad
		}
		cli.Line(w, t, "Not joined (%s)", c.Path)
		if c.Error != "" {
			cli.KV(w, "error", "%s", cli.ToneBad.Paint(c.Error))
		} else {
			cli.KV(w, "join with", "%s %s", cli.CmdText(name+" worker join <link>"), cli.Dim("(from Machines on the server)"))
		}
	} else {
		cli.Line(w, workerTone(st), "Machine %d (%s) of %s", c.MachineID, c.Label, c.URL)
		cli.KV(w, "config", "%s", c.Path)
		if worker.Unencrypted(c.URL) {
			cli.Warn(w, unencryptedWarning)
		}
	}
	if s := st.Server; s != nil {
		switch {
		case s.Status != "":
			seen := ""
			if s.LastSeenAt != nil {
				seen = cli.Dim(" (last seen " + s.LastSeenAt.Local().Format(time.DateTime) + ")")
			}
			cli.KV(w, "server says", "%s%s", cli.StateTone(s.Status).Paint(s.Status), seen)
		default:
			cli.KV(w, "server", "%s %s", cli.ToneBad.Paint("unreachable:"), s.Error)
		}
	}
	if p := st.Process; p != nil {
		mode := "foreground"
		if p.Managed {
			mode = "worker service"
		}
		state := cli.OrNone(p.State)
		cli.KV(w, "process", "pid %d (%s, %s), channel %s", p.PID, mode, p.Version, cli.StateTone(state).Paint(state))
		if len(p.Gateway) > 0 {
			cli.KV(w, "gateway", "%s", strings.Join(p.Gateway, ", "))
		}
		if p.LastError != "" {
			cli.KV(w, "last error", "%s", cli.ToneBad.Paint(p.LastError))
		}
		if p.Observation != "" {
			cli.KV(w, "observation", "%s", strings.ReplaceAll(p.Observation, "_", " "))
		}
		if p.ObservationLost > 0 {
			cli.KV(w, "observations lost", "%d", p.ObservationLost)
		}
		if p.ObservationError != "" {
			cli.KV(w, "observation error", "%s", cli.ToneBad.Paint(p.ObservationError))
		}
	} else if c.Joined {
		cli.KV(w, "process", "%s %s", cli.ToneWarn.Paint("not running"), cli.Dim("("+name+" worker service start, or "+name+" worker run)"))
	}
	if u := st.Update; u != nil {
		target := shortTarget(u.Target)
		if u.State == workerchan.UpdateRunning {
			cli.KV(w, "update", "%s %s", cli.ToneWarn.Paint("installing"), target)
			return
		}
		cli.KV(w, "last update", "%s: %s", cli.ToneBad.Paint(target+" failed"), u.Message)
		if u.Fix != "" {
			cli.KV(w, "fix", "%s", u.Fix)
		}
		cli.KV(w, "retry with", "%s %s", cli.CmdText(name+" worker update"), cli.Dim("(log: "+filepath.Join(worker.Dir(c.Path), worker.UpdateLog)+")"))
	}
}

// shortTarget is an update target as people read it: a version, or the
// start of a commit.
func shortTarget(to string) string {
	if len(to) == 40 {
		return to[:7]
	}
	return to
}

// workerTone is a joined worker's heading tone: ok when the server reports
// it online, warn while connecting or not running, bad when unreachable,
// offline or revoked.
func workerTone(st worker.Status) cli.Tone {
	if s := st.Server; s != nil {
		if s.Status == "" {
			return cli.ToneBad
		}
		return cli.StateTone(s.Status)
	}
	if st.Process == nil {
		return cli.ToneWarn
	}
	return cli.StateTone(st.Process.State)
}
