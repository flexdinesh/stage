package formfactor

import (
	"os"
	"path/filepath"
	"strings"
)

func detect() string { return fromLinux(readLinux("/")) }

// readLinux reads the facts under root ("/"; a fixture in tests). A file it
// cannot read leaves its fact empty.
func readLinux(root string) linuxHost {
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	h := linuxHost{
		CPUInfo: read("proc/cpuinfo"),
		Vendor:  read("sys/class/dmi/id/sys_vendor"),
		Product: read("sys/class/dmi/id/product_name"),
		Chassis: read("sys/class/dmi/id/chassis_type"),
	}
	// Docker and Podman mark their containers; Kubernetes mounts its service
	// account directory.
	for _, path := range []string{".dockerenv", "run/.containerenv", "var/run/secrets/kubernetes.io"} {
		if _, err := os.Stat(filepath.Join(root, path)); err == nil {
			h.Contained = true
		}
	}
	supplies, _ := filepath.Glob(filepath.Join(root, "sys/class/power_supply/*"))
	for _, dir := range supplies {
		rel, err := filepath.Rel(root, dir)
		// A peripheral's battery has the scope Device.
		if err == nil && read(filepath.Join(rel, "type")) == "Battery" && read(filepath.Join(rel, "scope")) != "Device" {
			h.Battery = true
		}
	}
	return h
}
