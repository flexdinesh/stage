package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func hasNote(r Report, sub string) bool {
	for _, n := range r.Notes {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

func hasWarning(r Report, sub string) bool {
	for _, n := range r.Warnings {
		if strings.Contains(n, sub) {
			return true
		}
	}
	return false
}

func TestStartFreshEnablesLoginStartup(t *testing.T) {
	w := newWorld(t, "linux")
	r := start(t, w)
	mustOK(t, w, r)
	if !w.enabled || r.Changes.LoginStartup == nil || !*r.Changes.LoginStartup {
		t.Fatalf("login startup not on: enabled %t %+v\n%s", w.enabled, r.Changes, w.callLog())
	}
	if !hasNote(r, "login startup on") || !hasNote(r, "stage service disable") {
		t.Fatalf("notes %v", r.Notes)
	}
	if r.Status == nil || !r.Status.Definition.LoginStartup || hasProblem(r.Status, "login_startup_off") {
		t.Fatalf("status %+v", r.Status)
	}
	log := w.callLog()
	if strings.Index(log, "daemon-reload") > strings.Index(log, "enable stage.service") {
		t.Fatalf("enabled before the manager loaded the unit:\n%s", log)
	}
}

func TestStartAfterDisableStaysOff(t *testing.T) {
	w := newWorld(t, "linux")
	mustOK(t, w, start(t, w))
	mustOK(t, w, w.ctl().Disable(ctx))
	mustOK(t, w, w.ctl().Stop(ctx, time.Second))
	r := start(t, w)
	mustOK(t, w, r)
	if w.enabled || r.Changes.LoginStartup != nil || w.called("enable stage.service") != 1 {
		t.Fatalf("a later start changed login startup: enabled %t %+v\n%s", w.enabled, r.Changes, w.callLog())
	}
	r = w.ctl().Restart(ctx, StartOptions{Wait: 2 * time.Second})
	mustOK(t, w, r)
	if w.enabled {
		t.Fatal("restart turned login startup back on")
	}
	if r.Status == nil || !hasProblem(r.Status, "login_startup_off") {
		t.Fatalf("no login_startup_off: %+v", r.Status)
	}
}

func TestStartNoLoginStartup(t *testing.T) {
	w := newWorld(t, "linux")
	r := w.ctl().Start(ctx, StartOptions{Wait: 2 * time.Second, NoLoginStartup: true})
	mustOK(t, w, r)
	if w.enabled || w.called("enable stage.service") != 0 || r.Changes.LoginStartup == nil || *r.Changes.LoginStartup {
		t.Fatalf("opt-out ignored: enabled %t %+v", w.enabled, r.Changes)
	}
	if !hasNote(r, "--no-login-startup") || !hasNote(r, "stage service enable") {
		t.Fatalf("notes %v", r.Notes)
	}
	// The flag only applies to a first registration.
	mustOK(t, w, w.ctl().Enable(ctx, ""))
	r = w.ctl().Start(ctx, StartOptions{Wait: 2 * time.Second, NoLoginStartup: true})
	mustOK(t, w, r)
	if !w.enabled || r.Changes.LoginStartup != nil {
		t.Fatalf("--no-login-startup changed an existing definition: enabled %t %+v", w.enabled, r.Changes)
	}
}

func TestRestartFreshEnablesLoginStartup(t *testing.T) {
	w := newWorld(t, "linux")
	r := w.ctl().Restart(ctx, StartOptions{Wait: 2 * time.Second})
	mustOK(t, w, r)
	if !w.enabled || r.Changes.LoginStartup == nil || !*r.Changes.LoginStartup {
		t.Fatalf("restart of a fresh definition: enabled %t %+v", w.enabled, r.Changes)
	}
}

func TestWorkerStartFreshEnablesLoginStartup(t *testing.T) {
	w := newWorkerWorld(t, "linux")
	w.join()
	r := start(t, w)
	mustOK(t, w, r)
	if !w.enabled || w.called("enable stage-worker.service") != 1 || r.Changes.LoginStartup == nil || !*r.Changes.LoginStartup {
		t.Fatalf("worker login startup: enabled %t %+v\n%s", w.enabled, r.Changes, w.callLog())
	}
	if !hasNote(r, "stage worker service disable") {
		t.Fatalf("notes %v", r.Notes)
	}
	mustOK(t, w, w.ctl().Disable(ctx))
	mustOK(t, w, w.ctl().Stop(ctx, 2*time.Second))
	mustOK(t, w, start(t, w))
	if w.enabled {
		t.Fatal("worker start after disable turned login startup on")
	}
	st, _ := w.ctl().Status(ctx)
	if !hasProblem(&st, "login_startup_off") {
		t.Fatalf("problems %v", st.Problems)
	}
}

func TestWorkerLaunchdLoginCopy(t *testing.T) {
	w := newWorkerWorld(t, "darwin")
	w.join()
	mustOK(t, w, start(t, w))
	if b, err := os.ReadFile(filepath.Join(w.home, "Library", "LaunchAgents", LabelFor(RoleWorker)+".plist")); err != nil || !strings.Contains(string(b), "<string>worker</string>") {
		t.Fatalf("worker login copy: %v", err)
	}
}

func TestLoginStartupNoteLinger(t *testing.T) {
	w := newWorld(t, "linux")
	w.linger = "no"
	r := start(t, w)
	mustOK(t, w, r)
	if !hasNote(r, "lingering is off") || !hasNote(r, "stage service linger on") {
		t.Fatalf("linger off notes %v", r.Notes)
	}
	w2 := newWorld(t, "linux")
	r = start(t, w2)
	mustOK(t, w2, r)
	if hasNote(r, "linger on`") || !hasNote(r, "lingering is on") {
		t.Fatalf("linger on notes %v", r.Notes)
	}
	w3 := newWorld(t, "linux")
	w3.linger = "no"
	r = w3.ctl().Enable(ctx, "")
	mustOK(t, w3, r)
	if !hasNote(r, "stage service linger on") {
		t.Fatalf("enable notes %v", r.Notes)
	}
	w4 := newWorkerWorld(t, "linux")
	w4.linger = "no"
	w4.join()
	r = start(t, w4)
	mustOK(t, w4, r)
	if !hasNote(r, "stage worker service linger on") {
		t.Fatalf("worker notes %v", r.Notes)
	}
}

func TestLinger(t *testing.T) {
	w := newWorld(t, "linux")
	w.linger = "no"
	r := w.ctl().Linger(ctx, true)
	mustOK(t, w, r)
	if w.linger != "yes" || w.called("loginctl enable-linger") != 1 || r.Changes.Linger == nil || !*r.Changes.Linger {
		t.Fatalf("linger on: %s %+v\n%s", w.linger, r.Changes, w.callLog())
	}
	if !hasWarning(r, "every user service") {
		t.Fatalf("warnings %v", r.Warnings)
	}
	if r.Status == nil || r.Status.Manager.Linger == nil || !*r.Status.Manager.Linger || hasProblem(r.Status, "linger_off") {
		t.Fatalf("status %+v", r.Status)
	}
	// Already on: no loginctl call.
	r = w.ctl().Linger(ctx, true)
	mustOK(t, w, r)
	if w.called("enable-linger") != 1 || r.Changes.Linger != nil || !strings.Contains(r.Message, "already on") {
		t.Fatalf("no-op: %+v %q", r.Changes, r.Message)
	}
	r = w.ctl().Linger(ctx, false)
	mustOK(t, w, r)
	if w.linger != "no" || w.called("loginctl disable-linger") != 1 || r.Changes.Linger == nil || *r.Changes.Linger {
		t.Fatalf("linger off: %s %+v", w.linger, r.Changes)
	}
	if r.Status == nil || !hasProblem(r.Status, "linger_off") {
		t.Fatalf("status after off %+v", r.Status)
	}
	// Lingering never starts or registers a service.
	if w.called("systemctl --user --no-pager start") != 0 || w.srv != nil {
		t.Fatalf("linger touched the service:\n%s", w.callLog())
	}
	if _, err := os.Stat(w.unitPath()); !os.IsNotExist(err) {
		t.Fatal("linger wrote a definition")
	}
}

func TestLingerRefused(t *testing.T) {
	w := newWorld(t, "linux")
	w.linger, w.lingerRefused = "no", true
	r := w.ctl().Linger(ctx, true)
	if r.OK || r.Code != CodeFailed || !strings.Contains(r.Message, "Access denied") || !strings.Contains(r.Fix, "loginctl enable-linger") {
		t.Fatalf("refusal: %d %q fix %q", r.Code, r.Message, r.Fix)
	}
	if w.linger != "no" {
		t.Fatal("linger changed")
	}
}

func TestLingerDarwinAndRoot(t *testing.T) {
	w := newWorld(t, "darwin")
	if r := w.ctl().Linger(ctx, true); r.Code != CodeUnavailable || w.called("loginctl") != 0 {
		t.Fatalf("darwin: %d %q", r.Code, r.Message)
	}
	w2 := newWorld(t, "linux")
	d := w2.deps()
	d.Root = true
	if r := New(d).Linger(ctx, true); r.Code != CodeInvalid || w2.called("enable-linger") != 0 {
		t.Fatalf("root: %d %q", r.Code, r.Message)
	}
	w3 := newWorld(t, "linux")
	w3.env["SUDO_USER"] = "someone"
	if r := w3.ctl().Linger(ctx, true); r.Code != CodeInvalid || w3.called("enable-linger") != 0 {
		t.Fatalf("sudo: %d %q", r.Code, r.Message)
	}
}

func TestWorkerLinger(t *testing.T) {
	w := newWorkerWorld(t, "linux")
	w.linger = "no"
	r := w.ctl().Linger(ctx, true)
	mustOK(t, w, r)
	if w.linger != "yes" || !hasWarning(r, "stage worker service linger off") {
		t.Fatalf("worker linger: %s %v", w.linger, r.Warnings)
	}
}

func TestLoginStartupOffProblem(t *testing.T) {
	w := newWorld(t, "linux")
	// No definition: nothing to start at login yet.
	st, _ := w.ctl().Status(ctx)
	if hasProblem(&st, "login_startup_off") {
		t.Fatalf("not installed but login_startup_off: %v", st.Problems)
	}
	mustOK(t, w, w.ctl().Start(ctx, StartOptions{Wait: 2 * time.Second, NoLoginStartup: true}))
	st, code := w.ctl().Status(ctx)
	if code != CodeOK || !hasProblem(&st, "login_startup_off") {
		t.Fatalf("status %d %v", code, st.Problems)
	}
	for _, p := range st.Problems {
		if p.Code == "login_startup_off" && !strings.Contains(p.Fix, "stage service enable") {
			t.Fatalf("fix %q", p.Fix)
		}
	}
	mustOK(t, w, w.ctl().Enable(ctx, ""))
	st, _ = w.ctl().Status(ctx)
	if hasProblem(&st, "login_startup_off") {
		t.Fatalf("enabled but login_startup_off: %v", st.Problems)
	}
}
