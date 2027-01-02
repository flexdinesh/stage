package worker_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/delivery"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/serve"
	"github.com/flexdinesh/stage/server/internal/skills"
	"github.com/flexdinesh/stage/server/internal/worker"
)

// fakeGitHub is the public repository acme/skills: its commits' files by path,
// and the one main is at ("": GitHub is away).
type fakeGitHub struct {
	t       *testing.T
	mu      sync.Mutex
	head    string
	commits map[string]map[string]string
}

func (g *fakeGitHub) moveTo(commit string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.head = commit
}

func (g *fakeGitHub) RoundTrip(r *http.Request) (*http.Response, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.head == "" {
		return nil, errors.New("no network")
	}
	status, body := http.StatusOK, []byte(nil)
	url := r.URL.String()
	commit, download := strings.CutPrefix(url, "https://codeload.github.com/acme/skills/tar.gz/")
	switch {
	case url == "https://api.github.com/repos/acme/skills":
		body = []byte(`{"full_name":"acme/skills","default_branch":"main"}`)
	case url == "https://api.github.com/repos/acme/skills/commits/main":
		body = []byte(g.head)
	case download && g.commits[commit] != nil:
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		err := w.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": commit}})
		for _, name := range slices.Sorted(maps.Keys(g.commits[commit])) {
			data, mode := g.commits[commit][name], int64(0o664)
			if strings.HasSuffix(name, ".sh") {
				mode = 0o775
			}
			werr := w.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: "skills-1/" + name, Mode: mode, Size: int64(len(data))})
			if werr == nil {
				_, werr = io.WriteString(w, data)
			}
			err = errors.Join(err, werr)
		}
		if err := errors.Join(err, w.Close(), z.Close()); err != nil {
			g.t.Error(err)
		}
		body = b.Bytes()
	default:
		status = http.StatusNotFound
	}
	return &http.Response{StatusCode: status, Status: fmt.Sprint(status), Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

// TestSharedSkills: a skill from a public repository reaches the main server's
// machine and a worker byte for byte, an update is the commit that was
// reviewed, a worker that was away catches up, and removing the skill leaves
// both home directories as they were.
func TestSharedSkills(t *testing.T) {
	short := isolate(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	// Larger than one message of the worker channel, and it does not compress.
	big := make([]byte, 1_300_000)
	if _, err := rand.NewChaCha8([32]byte{1}).Read(big); err != nil {
		t.Fatal(err)
	}
	one, two, three := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	md := func(name, text string) string {
		return "---\nname: " + name + "\ndescription: what it does\n---\n" + text + "\n"
	}
	gh := &fakeGitHub{t: t, head: one, commits: map[string]map[string]string{
		one:   {"README.md": "x", "a/review/SKILL.md": md("review", "one"), "a/review/bin/run.sh": "#!/bin/sh\r\n", "a/review/model.bin": string(big), "a/notes/SKILL.md": md("notes", "one")},
		two:   {"a/review/SKILL.md": md("review", "two"), "a/review/bin/run.sh": "#!/bin/sh\r\n", "a/review/new.txt": "new\n", "a/notes/SKILL.md": md("notes", "one")},
		three: {"a/review/SKILL.md": md("review", "three"), "a/notes/SKILL.md": md("notes", "one")},
	}}

	serverHome, home := filepath.Join(short, "h"), t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(serverHome, ".claude/settings.json"):    "{}",
		filepath.Join(home, ".claude/skills/review/SKILL.md"): "my own",
		filepath.Join(home, ".codex/config.toml"):             "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	serverBefore, before := homeFiles(t, serverHome), homeFiles(t, home)
	same := func(what, dir string, want map[string]string) {
		t.Helper()
		if got := homeFiles(t, dir); !maps.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", what, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		}
	}
	claude, codex := filepath.Join(home, ".claude/skills/review"), filepath.Join(home, ".agents/skills/review")
	local := filepath.Join(serverHome, ".claude/skills/review")
	holds := func(dir, commit string) {
		t.Helper()
		got := map[string]string{}
		for path, text := range homeFiles(t, dir) {
			mode, data, _ := strings.Cut(text, " ")
			if rel, err := filepath.Rel(dir, path); err == nil && mode[0] == '-' {
				got["a/review/"+rel] = data
				if exec := strings.Contains(mode, "x"); exec != strings.HasSuffix(rel, ".sh") {
					t.Fatalf("%s: mode %s", path, mode)
				}
			}
		}
		want := maps.Clone(gh.commits[commit])
		maps.DeleteFunc(want, func(path, _ string) bool { return !strings.HasPrefix(path, "a/review/") })
		if !maps.Equal(got, want) {
			t.Fatalf("%s has %v, want commit %s", dir, slices.Sorted(maps.Keys(got)), commit[:1])
		}
	}

	m := newMainWith(t, short, func(o *serve.Options) { o.SkillSource = gh })
	p, err := m.client().PairMachine(t.Context(), "box")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "w", worker.DirName, worker.ConfigFile)
	c, err := worker.Join(t.Context(), worker.JoinOptions{Link: p.Link, ConfigPath: cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	var done chan error
	stop := func() {}
	run := func(files *agentfiles.Manager) {
		ctx, cancel := context.WithCancel(context.Background())
		ended := make(chan error, 1)
		done, stop = ended, cancel
		go func() {
			ended <- worker.Run(ctx, worker.RunOptions{ConfigPath: cfgPath, Logger: quiet(), MinBackoff: 20 * time.Millisecond, MaxBackoff: 200 * time.Millisecond, AgentFiles: files})
		}()
	}
	t.Cleanup(func() { stop() })
	files := func() *agentfiles.Manager { return agentfiles.New(home, worker.Dir(cfgPath), nil, nil) }

	type reply struct {
		Code     string
		Commit   string
		From, To string
		Status   string
		// Skills is a listing, a library or what a machine uses.
		Skills []struct {
			ID           int64
			Name, Folder string
			Commit       string
			Files        int
		}
		Updates  []skills.Update
		Changes  []skills.Change
		Folders  []agentfiles.SkillFolder
		Machines []skills.Machine
	}
	call := func(method, path, body string, want int, headers ...string) reply {
		t.Helper()
		req, err := http.NewRequest(method, m.url+path, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		var out reply
		if err := json.Unmarshal(raw, &out); err != nil || res.StatusCode != want || res.Header.Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %s %v, want %d", method, path, res.StatusCode, raw, err, want)
		}
		return out
	}
	folder := func(r reply, agent string) string {
		for _, f := range r.Folders {
			if f.Name == "review" && slices.Contains(f.Agents, agent) {
				return f.Status
			}
		}
		return ""
	}
	box := fmt.Sprintf("/api/machines/%d/skills", c.MachineID)
	online := func(want string) {
		t.Helper()
		eventually(t, want, func() bool { return call("GET", box, "", 200).Status == want })
	}

	// No agent reads or changes any of it.
	for _, r := range [][2]string{{"GET", "/api/skills"}, {"POST", "/api/skills"}, {"POST", "/api/skills/find"}, {"POST", "/api/skills/check"}, {"GET", "/api/skills/1/changes"}, {"POST", "/api/skills/1/apply"}, {"DELETE", "/api/skills/1"},
		{"GET", box}, {"PUT", box + "/1"}, {"DELETE", box + "/1"}, {"POST", box + "/1/use"}} {
		for _, h := range [][2]string{{principal.ToolTransportHeader, "mcp"}, {agentctx.CallerHeader, "1:session"}} {
			if got := call(r[0], r[1], "{}", 403, h[0], h[1]); got.Code != "principal_forbidden" {
				t.Fatalf("%v as an agent: %+v", r, got)
			}
		}
	}

	run(files())
	online(delivery.StatusUpdated)
	found := call("POST", "/api/skills/find", `{"source":"https://github.com/acme/skills"}`, 200)
	if found.Commit != one || len(found.Skills) != 2 || found.Skills[1].Folder != "a/review" || found.Skills[1].Files != 3 {
		t.Fatalf("found %+v", found)
	}
	// The branch moves on before the person chooses.
	gh.moveTo(two)
	lib := call("POST", "/api/skills", fmt.Sprintf(`{"repository":"acme/skills","branch":"main","commit":%q,"folders":["a/review","a/notes"]}`, one), 201)
	if len(lib.Skills) != 2 || lib.Skills[1].Name != "review" || lib.Skills[1].Commit != one {
		t.Fatalf("added %+v", lib)
	}
	id := lib.Skills[1].ID
	same("nothing by itself", home, before)

	// No machine needs GitHub.
	gh.moveTo("")
	skill, here := fmt.Sprintf("%s/%d", box, id), fmt.Sprintf("/api/machines/1/skills/%d", id)
	r := call("PUT", skill, "", 200)
	if r.Status != delivery.StatusUpdated || folder(r, "claude") != agentfiles.StatusOwn || folder(r, "codex") != agentfiles.StatusCurrent {
		t.Fatalf("added to the worker: %+v", r)
	}
	holds(codex, one)
	if r := call("POST", skill+"/use", `{"agent":"claude"}`, 200); folder(r, "claude") != agentfiles.StatusCurrent {
		t.Fatalf("use: %+v", r)
	}
	holds(claude, one)
	if r := call("POST", skill+"/use", `{"agent":"cursor"}`, 409); r.Code != "agent_not_found" {
		t.Fatalf("an agent that is not there: %+v", r)
	}
	if r := call("POST", here+"/use", `{"agent":"claude"}`, 409); r.Code != skills.CodeNotOnMachine {
		t.Fatalf("use before it was added: %+v", r)
	}
	if r := call("PUT", here, "", 200); folder(r, "claude") != agentfiles.StatusCurrent {
		t.Fatalf("added here: %+v", r)
	}
	holds(local, one)

	// The person reviews two, and the branch is at three when they apply it.
	if r := call("POST", "/api/skills/check", "", 200); r.Updates[0].Problem == "" || r.Updates[1].Problem == "" {
		t.Fatalf("check without GitHub: %+v", r)
	}
	gh.moveTo(two)
	if r := call("POST", "/api/skills/check", "", 200); len(r.Updates) != 2 || r.Updates[0].Commit != "" || r.Updates[1] != (skills.Update{ID: id, Commit: two}) {
		t.Fatalf("check: %+v", r.Updates)
	}
	review := call("GET", fmt.Sprintf("/api/skills/%d/changes?commit=%s", id, two), "", 200)
	var changed []string
	for _, c := range review.Changes {
		changed = append(changed, c.Path+" "+c.Change)
	}
	if review.From != one || review.To != two || !slices.Equal(changed, []string{"SKILL.md changed", "model.bin removed", "new.txt added"}) {
		t.Fatalf("review: %+v", review)
	}
	holds(codex, one)
	gh.moveTo(three)
	stop()
	<-done
	eventually(t, "the worker to be away", func() bool { return call("GET", box, "", 200).Status == delivery.StatusOffline })
	if r := call("GET", box, "", 200); folder(r, "claude") != agentfiles.StatusCurrent {
		t.Fatalf("last known folders: %+v", r)
	}
	apply := fmt.Sprintf(`{"from":%q,"commit":%q}`, one, two)
	r = call("POST", fmt.Sprintf("/api/skills/%d/apply", id), apply, 200)
	if len(r.Machines) != 2 || r.Machines[0].Status != delivery.StatusUpdated || r.Machines[1].Status != delivery.StatusOffline {
		t.Fatalf("apply: %+v", r.Machines)
	}
	if r := call("POST", fmt.Sprintf("/api/skills/%d/apply", id), apply, 409); r.Code != "skill_changed" {
		t.Fatalf("applied twice: %+v", r)
	}
	holds(local, two)
	holds(codex, one)
	run(files())
	online(delivery.StatusUpdated)
	holds(claude, two)
	holds(codex, two)

	// A worker from before shared skills says so.
	stop()
	<-done
	run(nil)
	online(delivery.StatusWorkerOutdated)
	stop()
	<-done
	run(files())
	online(delivery.StatusUpdated)

	if r := call("DELETE", skill, "", 200); r.Status != delivery.StatusUpdated || len(r.Folders) != 0 {
		t.Fatalf("removed from the worker: %+v", r)
	}
	same("removed", home, before)
	holds(local, two)

	// Deleting it everywhere reaches a worker that is away later.
	call("PUT", skill, "", 200)
	call("POST", skill+"/use", `{"agent":"claude"}`, 200)
	holds(claude, two)
	stop()
	<-done
	eventually(t, "the worker to be away", func() bool { return call("GET", box, "", 200).Status == delivery.StatusOffline })
	if r := call("DELETE", fmt.Sprintf("/api/skills/%d", id), "", 200); len(r.Machines) != 2 {
		t.Fatalf("deleted: %+v", r)
	}
	same("deleted here", serverHome, serverBefore)
	holds(claude, two)
	run(files())
	online(delivery.StatusUpdated)
	same("deleted on the worker", home, before)

	// Removing the machine takes its skills along.
	notes := fmt.Sprintf("%s/%d", box, call("GET", "/api/skills", "", 200).Skills[0].ID)
	if r := call("PUT", notes, "", 200); r.Status != delivery.StatusUpdated || len(r.Folders) != 2 {
		t.Fatalf("notes: %+v", r)
	}
	if err := m.client().RemoveMachine(t.Context(), c.MachineID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, worker.ErrRevoked) {
		t.Fatalf("removed worker: %v", err)
	}
	same("machine removed", home, before)
}
