package worker

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFingerprint(t *testing.T) {
	a := Fingerprint("0123456789abcdef", "stage", "/home/u/.local/share/stage/worker")
	if len(a) != 64 {
		t.Fatalf("fingerprint %q: want 64 hex characters", a)
	}
	if a != Fingerprint(" 0123456789abcdef\n", "stage", "/home/u/.local/share/stage/worker") {
		t.Fatal("same host, identity and directory differ")
	}
	for name, other := range map[string]string{
		"host":      Fingerprint("fedcba9876543210", "stage", "/home/u/.local/share/stage/worker"),
		"identity":  Fingerprint("0123456789abcdef", "stage-dev", "/home/u/.local/share/stage/worker"),
		"directory": Fingerprint("0123456789abcdef", "stage", "/tmp/worker"),
	} {
		if other == a {
			t.Errorf("another %s gives the same fingerprint", name)
		}
	}
	if got := Fingerprint("  ", "stage", "/w"); got != "" {
		t.Fatalf("no host id: %q", got)
	}
}

func TestIDFingerprint(t *testing.T) {
	a := IDFingerprint("pod-0", "stage")
	if len(a) != 64 || a != IDFingerprint(" pod-0\n", "stage") {
		t.Fatalf("id fingerprint %q", a)
	}
	if a == IDFingerprint("pod-1", "stage") || a == IDFingerprint("pod-0", "stage-dev") || a == Fingerprint("pod-0", "stage", "") {
		t.Fatal("another id, identity or kind of fingerprint gives the same value")
	}
	if IDFingerprint(" ", "stage") != "" {
		t.Fatal("blank id")
	}
}

// TestJoinFingerprintOrder: --id, then the OS machine id, then the worker
// dir's host id file (created once, kept).
func TestJoinFingerprintOrder(t *testing.T) {
	dir := t.TempDir()
	if got, err := joinFingerprint("pod-0", "osid", "stage", dir); err != nil || got != IDFingerprint("pod-0", "stage") {
		t.Fatalf("with id: %q, %v", got, err)
	}
	if got, err := joinFingerprint("", "osid", "stage", dir); err != nil || got != Fingerprint("osid", "stage", dir) {
		t.Fatalf("with OS id: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, HostIDFile)); !os.IsNotExist(err) {
		t.Fatalf("host id file written while an identity existed: %v", err)
	}
	first, err := joinFingerprint("", "", "stage", dir)
	if err != nil || len(first) != 64 {
		t.Fatalf("host id file: %q, %v", first, err)
	}
	again, err := joinFingerprint("", "", "stage", dir)
	if err != nil || again != first {
		t.Fatalf("host id file again: %q, %v; want %q", again, err, first)
	}
	if other, _ := joinFingerprint("", "", "stage", t.TempDir()); other == first {
		t.Fatal("another worker dir gives the same host id")
	}
}

func TestPlatformUUID(t *testing.T) {
	out := `+-o J314sAP  <class IOPlatformExpertDevice, id 0x100000255, registered, matched, active, busy 0 (12 ms), retain 39>
    {
      "IOPlatformSerialNumber" = "C02XXXX"
      "IOPlatformUUID" = "1A2B3C4D-0000-1111-2222-333344445555"
      "model" = <"MacBookPro18,3">
    }`
	if got := platformUUID(out); got != "1A2B3C4D-0000-1111-2222-333344445555" {
		t.Fatalf("uuid %q", got)
	}
	if got := platformUUID("nothing here"); got != "" {
		t.Fatalf("missing uuid %q", got)
	}
}
