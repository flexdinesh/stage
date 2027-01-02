package worker

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/filelock"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

// JoinOptions configure Join. A join takes a pairing link (Link) or a
// server URL and an enrollment key (URL and Key, ADR 0034).
type JoinOptions struct {
	// Link is the pairing link (<server>/join#<code>).
	Link string
	// URL is the main server's URL, joined with Key.
	URL string
	// Key is an enrollment key (stage_ek_...).
	Key string
	// ID is a stable identity the user passes (--id, STAGE_WORKER_ID): it
	// names the machine across rebuilds, before the OS machine id.
	ID string
	// ConfigPath is where worker.json is written.
	ConfigPath string
	// Label is the name this worker suggests (default: the host name). A
	// label given when the code was created wins on the server.
	Label string
	// Wait bounds how long a key join retries while the machine its
	// identity names is still connected from another worker (409
	// machine_active, until that channel times out). 0: no retry.
	Wait time.Duration
	HTTP *http.Client
	Now  func() time.Time
	// HostID is the OS machine id the host fingerprint is keyed by (nil:
	// HostMachineID).
	HostID func() string
	// Sleep waits between retries (nil: a context-aware sleep).
	Sleep func(context.Context, time.Duration) error
}

// JoinResult is a join: the saved config and whether the main server
// restored this host's removed machine (its id, tasks and connections).
type JoinResult struct {
	Config
	Restored bool
	// Rotated: a key join gave this identity's joined machine a new token
	// (its old worker was gone); its connections stayed active.
	Rotated bool
	// AlreadyJoined: worker.json already joined this server; nothing was
	// sent and no code or key was used.
	AlreadyJoined bool
	// Unverified: AlreadyJoined, but the server could not be asked whether
	// the token still works (unreachable); `worker run` reports it.
	Unverified bool
}

// AlreadyJoinedError: worker.json joined another server; leave first.
type AlreadyJoinedError struct {
	Path   string
	Config Config
}

func (e *AlreadyJoinedError) Error() string {
	return fmt.Sprintf("this machine already joined %s as machine %d (%s): run `stage worker leave` first, or join the other server or team from a separate worker under another OS account", e.Config.URL, e.Config.MachineID, e.Path)
}

// Join redeems the link's pairing code (or the enrollment key) for a machine
// token and writes worker.json (0600). It is idempotent: when worker.json
// already joined the same server with a token that works, it changes
// nothing; when that token was revoked, it joins again.
func Join(ctx context.Context, o JoinOptions) (Config, error) {
	r, err := JoinMachine(ctx, o)
	return r.Config, err
}

// JoinMachine is Join reporting what happened: it sends the host
// fingerprint, so a host that left gets its machine back.
func JoinMachine(ctx context.Context, o JoinOptions) (JoinResult, error) {
	var base, code string
	var err error
	switch {
	case o.Key != "" && o.Link != "":
		return JoinResult{}, errors.New("join with a pairing link or an enrollment key, not both")
	case o.Key != "":
		if !strings.HasPrefix(strings.TrimSpace(o.Key), "stage_ek_") {
			return JoinResult{}, errors.New("enrollment key: want stage_ek_... from Settings > Machines or `stage machine key add`")
		}
		if base, err = baseURL(strings.TrimRight(strings.TrimSpace(o.URL), "/")); err != nil {
			return JoinResult{}, err
		}
	default:
		if base, code, err = ParseLink(o.Link); err != nil {
			return JoinResult{}, err
		}
	}
	if c, err := LoadConfig(o.ConfigPath); err == nil {
		if c.URL != base {
			return JoinResult{}, &AlreadyJoinedError{Path: o.ConfigPath, Config: c}
		}
		err := newAPI(c.URL, c.Token, o.HTTP).do(ctx, "GET", "/api/worker/machine", nil, nil)
		switch {
		case err == nil:
			return JoinResult{Config: c, AlreadyJoined: true}, nil
		case !Revoked(err):
			return JoinResult{Config: c, AlreadyJoined: true, Unverified: true}, nil
		}
		// Revoked (the machine was removed): forget it and join again.
		dir := Dir(o.ConfigPath)
		for _, f := range []string{o.ConfigPath, filepath.Join(dir, StateFile), filepath.Join(dir, CredentialsFile)} {
			if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return JoinResult{}, err
			}
		}
	} else if !errors.Is(err, ErrNotJoined) {
		return JoinResult{}, err
	}
	if _, err := os.Stat(o.ConfigPath); !errors.Is(err, fs.ErrNotExist) {
		return JoinResult{}, fmt.Errorf("%s exists but is unusable; remove it or run `stage worker leave --local`", o.ConfigPath)
	}
	return join(ctx, o, base, code)
}

func join(ctx context.Context, o JoinOptions, base, code string) (JoinResult, error) {
	label := o.Label
	if label == "" {
		label, _ = os.Hostname()
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	// Prove the directory is writable before spending the one-time code.
	if err := os.MkdirAll(filepath.Dir(o.ConfigPath), 0o700); err != nil {
		return JoinResult{}, fmt.Errorf("worker dir: %w", err)
	}
	var out struct {
		MachineID int64  `json:"machineId"`
		Label     string `json:"label"`
		Token     string `json:"token"`
		Restored  bool   `json:"restored"`
		Rotated   bool   `json:"rotated"`
	}
	a := newAPI(base, "", o.HTTP)
	hostID := HostMachineID
	if o.HostID != nil {
		hostID = o.HostID
	}
	dir, err := filepath.Abs(filepath.Dir(o.ConfigPath))
	if err != nil {
		return JoinResult{}, err
	}
	fp, err := joinFingerprint(o.ID, hostID(), buildinfo.Identity, dir)
	if err != nil {
		return JoinResult{}, err
	}
	a.header = http.Header{workerchan.FingerprintHeader: {fp}}
	body := map[string]string{"label": label, "version": buildinfo.Version}
	if o.Key != "" {
		body["key"] = strings.TrimSpace(o.Key)
	} else {
		body["code"] = code
	}
	sleep := o.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	deadline := now().Add(o.Wait)
	for delay := time.Second; ; delay = min(2*delay, 15*time.Second) {
		err := a.do(ctx, "POST", "/api/worker/join", body, &out)
		if err == nil {
			break
		}
		var he *HTTPError
		if o.Key == "" || !errors.As(err, &he) || he.Code != "machine_active" || !now().Add(delay).Before(deadline) {
			return JoinResult{}, joinError(err)
		}
		if err := sleep(ctx, delay); err != nil {
			return JoinResult{}, err
		}
	}
	c := Config{Schema: ConfigSchema, URL: base, MachineID: out.MachineID, Label: out.Label, Token: out.Token, JoinedAt: now().UTC()}
	removeDetachedObservationFiles(o.ConfigPath)
	if err := SaveConfig(o.ConfigPath, c); err != nil {
		return JoinResult{}, fmt.Errorf("joined as machine %d but could not save %s (remove the machine in Machines and pair again): %w", c.MachineID, o.ConfigPath, err)
	}
	// A previous machine's final state (revoked, stopped) and harness
	// credentials no longer apply.
	_ = os.Remove(filepath.Join(Dir(o.ConfigPath), StateFile))
	_ = os.Remove(filepath.Join(Dir(o.ConfigPath), CredentialsFile))
	return JoinResult{Config: c, Restored: out.Restored, Rotated: out.Rotated}, nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func joinError(err error) error {
	var he *HTTPError
	if !errors.As(err, &he) {
		return fmt.Errorf("join: %w", err)
	}
	switch {
	case he.Code == "pairing_code_invalid":
		return errors.New("join: the pairing code is invalid, used or expired: create a new one (Settings > Machines > Add, or `stage machine pair`)")
	case he.Code == "enrollment_key_invalid":
		return errors.New("join: the enrollment key is invalid, revoked or expired: create a new one (Settings > Machines, or `stage machine key add`)")
	case he.Code == "api_version_mismatch", he.Code == "machine_active", he.Code == "enrollment_key_used_up":
		return fmt.Errorf("join: %s", he.Msg)
	}
	return fmt.Errorf("join: %w", err)
}

// LeaveOptions configure Leave.
type LeaveOptions struct {
	ConfigPath string
	// Local only deletes the local config (the main server is unreachable
	// or already removed the machine).
	Local bool
	HTTP  *http.Client
	// AgentFiles are the shared instructions and skills, taken away here unless a worker
	// process still runs, which does it as it stops (nil: none).
	AgentFiles *agentfiles.Manager
}

// LeaveResult is what Leave did.
type LeaveResult struct {
	Config Config `json:"-"`
	// Removed: the main server removed the machine (false with Local, or
	// when it had already been removed).
	Removed bool `json:"removed"`
	// AlreadyRemoved: the server refused the token (removed before).
	AlreadyRemoved bool `json:"alreadyRemoved"`
	// Kept are shared instructions files and skills that stay because they
	// changed.
	Kept []string `json:"kept,omitempty"`
	// Running: a worker process still holds the directory; it stops on its
	// next request (its token is revoked).
	Running bool `json:"running"`
}

// Leave removes this machine from the main server (unless Local) and
// deletes worker.json, worker.state.json and the harness credentials
// (credentials.json). The lock file is kept (lock files are never deleted).
func Leave(ctx context.Context, o LeaveOptions) (LeaveResult, error) {
	var res LeaveResult
	c, err := LoadConfig(o.ConfigPath)
	if err != nil && !(o.Local && !errors.Is(err, ErrNotJoined)) {
		return res, err
	}
	res.Config = c
	if !o.Local {
		err := newAPI(c.URL, c.Token, o.HTTP).do(ctx, "POST", "/api/worker/leave", nil, nil)
		switch {
		case err == nil:
			res.Removed = true
		case Revoked(err):
			res.AlreadyRemoved = true
		default:
			return res, fmt.Errorf("leave: %w (to forget this machine locally anyway: `stage worker leave --local`, then remove it in Machines)", err)
		}
	}
	dir := Dir(o.ConfigPath)
	for _, f := range []string{o.ConfigPath, filepath.Join(dir, StateFile), filepath.Join(dir, CredentialsFile)} {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return res, err
		}
	}
	res.Running, _, _ = ReadHolder(dir)
	if !res.Running {
		removeDetachedObservationFiles(o.ConfigPath)
		res.Kept = o.AgentFiles.Off()
	}
	return res, nil
}

// A running worker still owns these files. Leave lets it clear them after it
// stops. Join fingerprints also prevent an old worker's files being reused.
func removeDetachedObservationFiles(configPath string) {
	dir := Dir(configPath)
	path := filepath.Join(dir, LockFile)
	if held, err := filelock.Held(path); err != nil || held {
		return
	}
	lock, err := filelock.Acquire(path, 0o600)
	if err != nil {
		return
	}
	defer lock.Release()
	if _, err := os.Lstat(configPath); errors.Is(err, os.ErrNotExist) {
		removeObservationFiles(dir)
	}
}

func removeObservationFiles(dir string) {
	_ = os.Remove(filepath.Join(dir, watchFile))
	_ = os.Remove(filepath.Join(dir, "settings-cache.json"))
	_ = os.RemoveAll(filepath.Join(dir, outboxDir))
}
