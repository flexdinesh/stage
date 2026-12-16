package distro

import "testing"

func TestID(t *testing.T) {
	for name, tc := range map[string]struct{ release, want string }{
		"plain":             {"NAME=\"Arch Linux\"\nID=arch\nBUILD_ID=rolling\n", "arch"},
		"double quoted":     {"ID=\"opensuse-tumbleweed\"\n", "opensuse-tumbleweed"},
		"single quoted":     {"ID='debian'\n", "debian"},
		"derivative is not": {"ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n", "linuxmint"},
		"version keys":      {"VERSION_ID=\"24.04\"\nBUILD_ID=x\n", ""},
		"commented":         {"#ID=arch\n", ""},
		"malformed":         {"ID=\"Arch Linux\"\n", ""},
		"empty":             {"", ""},
	} {
		if got := id(tc.release); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}
