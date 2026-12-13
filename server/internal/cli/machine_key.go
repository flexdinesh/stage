package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
)

// runMachineKey is `stage machine key add|ls|rm`: enrollment keys that join
// unattended workers (ADR 0034, docs/api.md "Enrollment keys").
func runMachineKey(ctx context.Context, env Env, args []string) error {
	v, rest := verb(args, "ls")
	c := newCmd(env, "machine key "+v)
	var label, expires, policy, out string
	var maxUses int64
	switch v {
	case "ls", "list", "rm":
	case "add":
		c.fs.StringVar(&label, "label", "", "name for the key (what it is for)")
		c.fs.StringVar(&expires, "expires", "", "when it stops joining machines: a duration (720h, 30d) or an RFC 3339 time (default never)")
		c.fs.Int64Var(&maxUses, "max-uses", 0, "machines it may add (default no limit; re-joins are free)")
		c.fs.StringVar(&policy, "update-policy", "", "update policy of the machines it adds: off, notify or auto (default notify)")
		c.fs.StringVar(&out, "out", "", "write the key to this new file (0600) instead of printing it")
	default:
		return usagef("machine key %s: unknown (want add, ls or rm)", v)
	}
	if err := c.parse(rest); err != nil {
		return err
	}
	cl := c.apiClient()
	switch v {
	case "ls", "list":
		if len(c.pos) > 0 {
			return usagef("machine key ls: unexpected argument %q", c.pos[0])
		}
		ks, err := cl.EnrollmentKeys(ctx)
		if err != nil {
			return err
		}
		return c.out(ks, func(w io.Writer) { printEnrollmentKeys(w, ks) })
	case "rm":
		id, err := c.oneID()
		if err != nil {
			return err
		}
		if err := cl.RevokeEnrollmentKey(ctx, id); err != nil {
			return err
		}
		return c.out(map[string]any{"id": id, "revoked": true}, func(w io.Writer) {
			success(w, "Revoked enrollment key %d %s", id, dim("(machines it joined keep their own tokens)"))
		})
	}
	if len(c.pos) > 0 {
		return usagef("machine key add: unexpected argument %q (name it with --label)", c.pos[0])
	}
	in := client.EnrollmentKeyInput{Label: label, UpdatePolicy: policy}
	if expires != "" {
		t, err := parseExpiry(expires, time.Now())
		if err != nil {
			return usagef("machine key add: %v", err)
		}
		in.ExpiresAt = &t
	}
	if maxUses < 0 {
		return usagef("machine key add: --max-uses must be at least 1")
	}
	if maxUses > 0 {
		in.MaxUses = &maxUses
	}
	var f *os.File
	if out != "" {
		// Create the file first, so a key is never minted that cannot be
		// saved.
		var err error
		if f, err = os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err != nil {
			return fmt.Errorf("key file: %w", err)
		}
		defer f.Close()
	}
	k, err := cl.CreateEnrollmentKey(ctx, in)
	if err != nil {
		if f != nil {
			_ = os.Remove(out)
		}
		return err
	}
	if f != nil {
		if _, err := f.WriteString(k.Key + "\n"); err != nil {
			return fmt.Errorf("created enrollment key %d but could not save it to %s (revoke it with `machine key rm %d`): %w", k.ID, out, k.ID, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("created enrollment key %d but could not save it to %s (revoke it with `machine key rm %d`): %w", k.ID, out, k.ID, err)
		}
		k.Key = ""
	}
	return c.out(k, func(w io.Writer) { printNewEnrollmentKey(w, k, out) })
}

// parseExpiry reads a duration (Go syntax, or whole days as "30d") from now,
// or an RFC 3339 time.
func parseExpiry(v string, now time.Time) (time.Time, error) {
	if days, ok := strings.CutSuffix(v, "d"); ok {
		if n, err := strconv.Atoi(days); err == nil && n > 0 {
			return now.Add(time.Duration(n) * 24 * time.Hour), nil
		}
	}
	if d, err := time.ParseDuration(v); err == nil {
		if d <= 0 {
			return time.Time{}, fmt.Errorf("--expires must be in the future")
		}
		return now.Add(d), nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("--expires %q: want a duration (720h, 30d) or an RFC 3339 time", v)
	}
	return t, nil
}

func printNewEnrollmentKey(w io.Writer, k client.NewEnrollmentKey, file string) {
	success(w, "Enrollment key %d ready %s", k.ID, dim("("+keyLimits(k.EnrollmentKey)+")"))
	if file != "" {
		kv(w, "saved", "%s", file)
	} else {
		kv(w, "key", "%s", k.Key)
		fmt.Fprintln(w, dim("  Shown once. Store it as a secret file on the machines to join."))
	}
	if k.Install != "" {
		nextStepsOn(w, "on each machine (an init script or a container's start command)", step{k.Install, "install a headless worker"}, step{k.Command + " && " + k.CLI + " worker run", "join (again on every boot) and run"})
		return
	}
	nextStepsOn(w, "on each machine (an init script or a container's start command)", step{k.Command + " && " + k.CLI + " worker run", "join (again on every boot) and run"})
}

// keyLimits is a key's expiry and use limit in words.
func keyLimits(k client.EnrollmentKey) string {
	exp := "never expires"
	if k.ExpiresAt != nil {
		exp = "expires " + k.ExpiresAt.Local().Format("2006-01-02 15:04")
	}
	uses := "no machine limit"
	if k.MaxUses != nil {
		uses = fmt.Sprintf("%d of %d machines used", k.Uses, *k.MaxUses)
	}
	return exp + ", " + uses
}

func printEnrollmentKeys(w io.Writer, ks []client.EnrollmentKey) {
	if len(ks) == 0 {
		fmt.Fprintln(w, dim("No enrollment keys."))
		return
	}
	table(w, "ID\tLABEL\tUSES\tEXPIRES\tUPDATE\tLAST USED", func(tw io.Writer) {
		for _, k := range ks {
			uses := strconv.FormatInt(k.Uses, 10)
			if k.MaxUses != nil {
				uses += "/" + strconv.FormatInt(*k.MaxUses, 10)
			}
			exp := "never"
			if k.ExpiresAt != nil {
				exp = ts(k.ExpiresAt)
				if k.Expired {
					exp += " (expired)"
				}
			}
			label, policy := k.Label, k.UpdatePolicy
			if label == "" {
				label = "-"
			}
			if policy == "" {
				policy = "default"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", k.ID, label, uses, exp, policy, ts(k.LastUsedAt))
		}
	})
}
