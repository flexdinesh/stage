package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"

	"github.com/flexdinesh/stage/server/internal/install"
	"github.com/flexdinesh/stage/server/internal/service"
)

func (e Env) InstallDeps() install.Deps {
	if e.Install != nil {
		return e.Install()
	}
	d := e.product.installer(e.Stderr, func() service.Deps { return e.ServiceDeps(e.product.role) })
	if e.Getenv != nil {
		d.Getenv = e.Getenv
		if h := e.Getenv("HOME"); h != "" {
			d.Home = h
		}
	}
	if e.Home != "" {
		d.Home = e.Home
	}
	return d
}

func (e Env) ReleaseSource(ctx context.Context, d install.Deps) install.Source {
	if e.Releases != nil {
		return e.Releases
	}
	return install.NewGitHub(install.Token(ctx, d))
}

func installFlags(name string) (*flag.FlagSet, *bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs, fs.Bool("json", false, "JSON output")
}

func parseFlags(env Env, fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(env.Stdout, env.Usage())
			return err
		}
		return Usagef("%s: %v", fs.Name(), err)
	}
	if fs.NArg() > 0 {
		return Usagef("%s: unexpected argument %q", fs.Name(), fs.Arg(0))
	}
	return nil
}

// runInstall is `stage install --from DIR`: scripts/install.sh,
// scripts/install-dev.sh and `stage update` run it with the new release's
// CLI (docs/install.md). After a successful install it prints how to set up
// agents (fresh) or to make sure they are (update); it installs no skill.
func runInstall(ctx context.Context, env Env, args []string) error {
	fs, asJSON := installFlags("install")
	var o install.Options
	fs.StringVar(&o.From, "from", "", "verified asset directory of the release")
	var headless, desktop, worker bool
	if env.product.role == service.RoleWorker {
		fs.BoolVar(&worker, "worker", true, "install Stage Worker")
	} else {
		fs.BoolVar(&headless, "headless", false, "CLI/server only")
		fs.BoolVar(&desktop, "desktop", false, "desktop app with its CLI/server (default)")
		fs.BoolVar(&o.NoService, "no-service", false, "headless: do not start the server service on a fresh install")
	}
	fs.StringVar(&o.CLIName, "cli-name", "", "name of the CLI on PATH (default the identity)")
	if err := parseFlags(env, fs, args); err != nil {
		return err
	}
	switch {
	case env.product.role == service.RoleWorker && !worker:
		return Usagef("install: this binary installs Stage Worker only")
	case worker:
		o.Mode = install.ModeWorker
	case headless && desktop:
		return Usagef("install: --headless and --desktop are exclusive")
	case headless:
		o.Mode = install.ModeHeadless
	case desktop:
		o.Mode = install.ModeDesktop
	}
	if o.From == "" {
		return Usagef("install: --from DIR is required")
	}
	return finishInstall(env, *asJSON, install.Install(ctx, env.InstallDeps(), o))
}

// finishInstall prints an install's result, then, after a successful one
// (not with --json), the agent setup guide: how to set agents up on a fresh
// install, to make sure they are on an update (a previous version).
func finishInstall(env Env, asJSON bool, r *install.Result) error {
	err := printInstall(env, asJSON, r)
	if r.OK && !asJSON {
		kind := guideSetup
		if r.Previous != "" {
			kind = guideUpdate
		}
		printAgentGuide(env.Output(), env.CLIName(), kind)
	}
	return err
}

// RunUpdate is `stage update`: installs the latest stable release (or
// --version) in this installation's mode through the release's own CLI.
func RunUpdate(ctx context.Context, env Env, args []string) error {
	fs, asJSON := installFlags("update")
	var o install.UpdateOptions
	fs.BoolVar(&o.Check, "check", false, "report installed and latest versions only")
	fs.StringVar(&o.Version, "version", "", "install this version (pre-releases and older versions only this way)")
	fs.StringVar(&o.From, "from", "", "install from a local asset directory instead of GitHub")
	if err := parseFlags(env, fs, args); err != nil {
		return err
	}
	d := env.InstallDeps()
	rec, err := install.Installed(d, env.Executable)
	if err != nil {
		return printInstall(env, *asJSON, installErr(err))
	}
	src := env.ReleaseSource(ctx, d)
	version, newer, err := install.Target(ctx, src, rec, o)
	if err != nil {
		return printInstall(env, *asJSON, installErr(err))
	}
	if o.Check {
		c := install.Check{Installed: rec.Version, Latest: version, Mode: rec.Mode, UpdateAvailable: newer}
		if env.product.role == service.RoleServer {
			if st := d.Service.Status(ctx); st.Stage.Reachable {
				c.Server = st.Stage.Version
			}
		}
		if *asJSON {
			return WriteJSON(env.Stdout, c)
		}
		w := env.Output()
		if newer {
			Warn(w, "Update available: %s", c.Latest)
		} else {
			Success(w, "Up to date")
		}
		KV(w, "installed", "%s %s", c.Installed, Dim("("+c.Mode+" mode)"))
		KV(w, "latest", "%s", c.Latest)
		if c.Server != "" {
			KV(w, "server", "%s", c.Server)
		}
		if newer {
			NextSteps(w, Step{rec.CLIName + " update", "install " + c.Latest})
		}
		return nil
	}
	if !newer && o.Version == "" && o.From == "" {
		err := printInstall(env, *asJSON, install.UpToDate(rec, version))
		if !*asJSON {
			printAgentGuide(env.Output(), rec.CLIName, guideUpdate)
		}
		return err
	}
	prep, err := install.Prepare(ctx, d, src, rec, version, o)
	if err != nil {
		return printInstall(env, *asJSON, installErr(err))
	}
	defer prep.Cleanup()
	cmdArgs := []string{"install", "--from", prep.Dir}
	if *asJSON {
		cmdArgs = append(cmdArgs, "--json")
	}
	cmd := exec.CommandContext(ctx, prep.CLI, cmdArgs...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, env.Stdout, env.Stderr
	if err := cmd.Run(); err != nil {
		var xe *exec.ExitError
		if errors.As(err, &xe) {
			return ExitError{xe.ExitCode()}
		}
		return printInstall(env, *asJSON, installErr(fmt.Errorf("running the new CLI: %w", err)))
	}
	return nil
}

// runUninstall is `stage uninstall`: removes the installation, keeps data.
func runUninstall(ctx context.Context, env Env, args []string) error {
	fs, asJSON := installFlags("uninstall")
	if err := parseFlags(env, fs, args); err != nil {
		return err
	}
	res := install.Uninstall(ctx, env.InstallDeps())
	return printInstall(env, *asJSON, res)
}

func installErr(err error) *install.Result {
	return &install.Result{Code: install.CodeOf(err), Message: err.Error(), Fix: install.FixOf(err), Notes: []string{}, Warnings: []string{}}
}

func printInstall(env Env, asJSON bool, r *install.Result) error {
	if env.Getenv != nil {
		if path := env.Getenv(install.ResultEnv); path != "" {
			if err := install.WriteResult(path, r); err != nil {
				fmt.Fprintf(env.stderr(), "recording the result: %v\n", err)
			}
		}
	}
	if asJSON {
		if err := WriteJSON(env.Stdout, r); err != nil {
			return err
		}
		return CodeErr(r.Code)
	}
	out := env.Output()
	printOutcome(out, env.stderr(), outcome{ok: r.OK, message: r.Message, fix: r.Fix, logTail: r.LogTail, notes: r.Notes, warnings: r.Warnings})
	if len(r.Retained) > 0 {
		fmt.Fprintf(out, "  %s\n", Dim("kept:"))
		for _, p := range r.Retained {
			fmt.Fprintf(out, "    %s\n", p)
		}
	}
	return CodeErr(r.Code)
}

// installInfo is the installation this binary belongs to (stage version).
func installInfo(env Env) *install.Record {
	return install.Lookup(env.InstallDeps(), env.Executable)
}

func (e Env) InstallFailure(err error) error { return printInstall(e, false, installErr(err)) }
