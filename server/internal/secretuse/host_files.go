package secretuse

import (
	"crypto/cipher"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/flexdinesh/stage/server/internal/filelock"
	"github.com/google/uuid"
)

// One operator pin and one catalog per installation. The OS account
// protects the current head separately from ciphertext backups. This is
// not the isolated proof's independent, rollback-resistant authority.
type hostVault struct {
	mu          sync.Mutex
	keys, files *os.Root
	head        vaultHead
	version     uint64
	instance    uuid.UUID
	store       *vault
}

func privateDir(path string) bool {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return false
	}
	for name := path; ; name = filepath.Dir(name) {
		info, err := os.Lstat(name)
		if err != nil || !info.IsDir() {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(st.Uid) != os.Geteuid() && st.Uid != 0 {
			return false
		}
		if name == path && (int(st.Uid) != os.Geteuid() || info.Mode().Perm() != 0700) {
			return false
		}
		if info.Mode().Perm()&0022 != 0 && !(st.Uid == 0 && info.Mode()&os.ModeSticky != 0) {
			return false
		}
		if name == "/" {
			return true
		}
	}
}

// EnableVault is called once before serving. No discovery, key creation
// or implicit reset on missing files. Never propagate paths or OS errors.
func (s *Service) EnableVault(dataDir, raw string) (func(), error) {
	var cfg struct {
		Directory  string `json:"directory"`
		KeyVersion uint64 `json:"keyVersion"`
	}
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, ErrUnavailable
	}
	data, err := filepath.EvalSymlinks(absolute)
	if err != nil || s.provider == nil || s.saved != nil || json.Unmarshal([]byte(raw), &cfg, json.RejectUnknownMembers(true)) != nil ||
		cfg.KeyVersion == 0 || !privateDir(cfg.Directory) || strings.HasPrefix(cfg.Directory+"/", data+"/") || strings.HasPrefix(data+"/", cfg.Directory+"/") {
		return nil, ErrUnavailable
	}
	keys, err := os.OpenRoot(cfg.Directory)
	if err != nil {
		return nil, ErrUnavailable
	}
	lock, err := filelock.Acquire(filepath.Join(cfg.Directory, "lock"), 0600)
	if err != nil {
		keys.Close()
		return nil, ErrUnavailable
	}
	h := &hostVault{keys: keys, version: cfg.KeyVersion, instance: uuid.New()}
	closeVault := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.store != nil {
			h.store.lock()
		}
		if h.files != nil {
			h.files.Close()
		}
		keys.Close()
		lock.Release()
	}
	ok := false
	defer func() {
		if !ok {
			closeVault()
		}
	}()
	dir := filepath.Join(data, "vault")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return nil, ErrUnavailable
	}
	if !privateDir(dir) {
		return nil, ErrUnavailable
	}
	h.files, err = os.OpenRoot(dir)
	if err != nil {
		return nil, ErrUnavailable
	}
	h.head, err = h.readHead()
	if err != nil || h.head.KeyVersion > h.version {
		return nil, ErrUnavailable
	}
	// An explicit bootstrap marker must never hide existing ciphertext.
	if h.head.Revision == uuid.Nil {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			return nil, ErrUnavailable
		}
	}
	if _, err = h.aead(vaultScope{}, h.head.KeyVersion); err != nil {
		return nil, ErrUnavailable
	}
	if h.head.KeyVersion != h.version {
		if _, err = h.aead(vaultScope{}, h.version); err != nil {
			return nil, ErrUnavailable
		}
	}
	s.saved = h
	ok = true
	return closeVault, nil
}

func (h *hostVault) open(name string, mode os.FileMode) (*os.File, error) {
	onDisk, err := os.Stat(h.keys.Name())
	if err != nil || !privateDir(h.keys.Name()) {
		return nil, ErrUnavailable
	}
	held, err := h.keys.Stat(".")
	if err != nil || !os.SameFile(held, onDisk) {
		return nil, ErrUnavailable
	}
	info, err := h.keys.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != mode {
		return nil, ErrUnavailable
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
		return nil, ErrUnavailable
	}
	f, err := h.keys.Open(name)
	if err != nil {
		return nil, ErrUnavailable
	}
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		f.Close()
		return nil, ErrUnavailable
	}
	return f, nil
}

func (h *hostVault) aead(_ vaultScope, version uint64) (cipher.AEAD, error) {
	f, err := h.open(fmt.Sprintf("key.%d", version), 0400)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer f.Close()
	return readKey(f)
}

func (h *hostVault) readHead() (vaultHead, error) {
	f, err := h.open("head", 0600)
	if err != nil {
		return vaultHead{}, ErrUnavailable
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 128))
	if err != nil || len(b) == 128 {
		return vaultHead{}, ErrUnavailable
	}
	if string(b) == "new\n" {
		return vaultHead{KeyVersion: h.version}, nil
	}
	var head vaultHead
	if json.Unmarshal(b, &head, json.RejectUnknownMembers(true)) != nil || head.KeyVersion == 0 || head.Revision == uuid.Nil {
		return vaultHead{}, ErrUnavailable
	}
	return head, nil
}

func (h *hostVault) current(_ vaultScope) (vaultHead, error) {
	head, err := h.readHead()
	if err != nil || head != h.head {
		return vaultHead{}, ErrUnavailable
	}
	return head, nil
}

// The process lock excludes other writers. Sync the new pointer only
// after vault.commit has synced the ciphertext and its directory.
func (h *hostVault) advance(scope vaultScope, from, to vaultHead) error {
	if head, err := h.current(scope); err != nil || head != from {
		return ErrUnavailable
	}
	name := "head." + uuid.NewString()
	f, err := h.keys.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrUnavailable
	}
	data, err := json.Marshal(to)
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil || h.keys.Rename(name, "head") != nil {
		return ErrUnavailable
	}
	dir, err := h.keys.Open(".")
	if err != nil {
		return ErrUnavailable
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return ErrUnavailable
	}
	h.head = to
	return nil
}
