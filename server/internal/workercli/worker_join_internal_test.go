package workercli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flexdinesh/stage/server/internal/cli"
)

func TestJoinOptionsFromFlagsAndEnv(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte(" stage_ek_3_abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	env := cli.Env{Getenv: func(k string) string { return vars[k] }}

	o, err := joinOptions(env, []string{"https://stage.example/join#stage_pc_1_x"}, "", "", "desk", time.Minute)
	if err != nil || o.Link != "https://stage.example/join#stage_pc_1_x" || o.Key != "" || o.Label != "desk" || o.Wait != 0 {
		t.Fatalf("pairing link %+v, %v", o, err)
	}
	o, err = joinOptions(env, []string{"https://stage.example"}, keyFile, " pod-0 ", "", time.Minute)
	if err != nil || o.URL != "https://stage.example" || o.Key != "stage_ek_3_abc" || o.ID != "pod-0" || o.Wait != time.Minute || o.Link != "" {
		t.Fatalf("key file %+v, %v", o, err)
	}
	// The environment fills what the flags leave out (a container's start
	// command).
	vars[joinURLEnv], vars[joinKeyFileEnv], vars[workerIDEnv] = "https://env.example", keyFile, "pod-9"
	o, err = joinOptions(env, nil, "", "", "", defaultJoinWait)
	if err != nil || o.URL != "https://env.example" || o.Key != "stage_ek_3_abc" || o.ID != "pod-9" {
		t.Fatalf("environment %+v, %v", o, err)
	}
	vars = map[string]string{}
	for name, c := range map[string]struct {
		pos     []string
		keyFile string
		want    string
	}{
		"nothing":       {nil, "", "want a pairing link"},
		"two":           {[]string{"a", "b"}, "", "want one"},
		"link with key": {[]string{"https://s/join#stage_pc_1_x"}, keyFile, "not a pairing link"},
		"missing file":  {[]string{"https://s"}, filepath.Join(t.TempDir(), "none"), "enrollment key"},
	} {
		if _, err := joinOptions(env, c.pos, c.keyFile, "", "", time.Minute); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v; want %q", name, err, c.want)
		}
	}
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := joinOptions(env, []string{"https://s"}, empty, "", "", time.Minute); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty key file: %v", err)
	}
}

func TestJoinFlagsAfterURL(t *testing.T) {
	env := cli.Env{Getenv: func(string) string { return "" }}
	path := filepath.Join(t.TempDir(), "missing-key")
	err := runWorker(t.Context(), env, []string{"join", "https://stage.example", "--id", "pod", "--key-file", path})
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("join should read the supplied key file: %v", err)
	}
}
