package worker

import "testing"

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
