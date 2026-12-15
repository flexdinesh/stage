package formfactor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLinux(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := readLinux(root); got != (linuxHost{}) {
		t.Fatalf("empty root = %+v", got)
	}
	write("sys/class/dmi/id/sys_vendor", "System76\n")
	write("sys/class/dmi/id/product_name", "Lemur Pro\n")
	write("sys/class/dmi/id/chassis_type", "9\n")
	write("sys/class/power_supply/AC/type", "Mains\n")
	write("sys/class/power_supply/hidpp_battery_0/type", "Battery\n")
	write("sys/class/power_supply/hidpp_battery_0/scope", "Device\n")
	want := linuxHost{Vendor: "System76", Product: "Lemur Pro", Chassis: "9"}
	if got := readLinux(root); got != want {
		t.Fatalf("a mouse's battery is not the machine's: %+v", got)
	}
	write("sys/class/power_supply/BAT0/type", "Battery\n")
	want.Battery = true
	if got := readLinux(root); got != want {
		t.Fatalf("laptop = %+v, want %+v", got, want)
	}
	write(".dockerenv", "")
	want.Contained = true
	if got := readLinux(root); got != want {
		t.Fatalf("container = %+v, want %+v", got, want)
	}
}
