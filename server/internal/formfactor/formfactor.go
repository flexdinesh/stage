// Package formfactor detects the hardware form of the machine this process
// runs on, best effort (ADR 0032 "Form factor"). The worker and the server's
// own machine report it; Stage picks the machine's icon from it.
package formfactor

import (
	"strings"
	"sync"
)

// Form factors (machines.form_factor); "" is unknown.
const (
	Laptop  = "laptop"
	Desktop = "desktop"
	Server  = "server"
)

// Host is this machine's form factor, detected once per process.
var Host = sync.OnceValue(detect)

// linuxHost is what Linux says about its hardware.
type linuxHost struct {
	// Contained: the process runs in a container.
	Contained bool
	// CPUInfo is /proc/cpuinfo.
	CPUInfo string
	// Vendor and Product are the DMI system vendor and product name.
	Vendor, Product string
	// Chassis is the SMBIOS chassis type, a number.
	Chassis string
	// Battery: the machine itself has one (not a mouse or a headset).
	Battery bool
}

// virtualHardware names hypervisors in DMI vendor and product names, for
// those whose guests' /proc/cpuinfo does not say so (ARM).
var virtualHardware = []string{"qemu", "kvm", "vmware", "virtualbox", "virtual machine", "xen", "bochs", "parallels", "amazon ec2", "google compute engine", "digitalocean", "openstack"}

// fromLinux: a container or a virtual machine is a server. Hardware goes by
// its chassis type, then its battery; with neither it is a server.
func fromLinux(h linuxHost) string {
	if h.Contained || hypervisorFlag(h.CPUInfo) {
		return Server
	}
	system := strings.ToLower(h.Vendor + " " + h.Product)
	for _, name := range virtualHardware {
		if strings.Contains(system, name) {
			return Server
		}
	}
	// SMBIOS 3.x "System Enclosure or Chassis Types".
	switch strings.TrimSpace(h.Chassis) {
	case "8", "9", "10", "11", "14", "30", "31", "32": // portable, laptop, notebook, hand held, sub notebook, tablet, convertible, detachable
		return Laptop
	case "3", "4", "5", "6", "7", "13", "15", "16", "24", "35", "36": // desktops, towers, all in one, space-saving, lunch box, sealed case, mini and stick PC
		return Desktop
	case "17", "23", "25", "28", "29": // main server, rack mount, multi-system, blade, blade enclosure
		return Server
	}
	if h.Battery {
		return Laptop
	}
	return Server
}

// hypervisorFlag reports whether the CPU flags say a hypervisor runs it.
func hypervisorFlag(cpuinfo string) bool {
	for line := range strings.SplitSeq(cpuinfo, "\n") {
		key, value, _ := strings.Cut(line, ":")
		if strings.TrimSpace(key) != "flags" {
			continue
		}
		for flag := range strings.FieldsSeq(value) {
			if flag == "hypervisor" {
				return true
			}
		}
		return false // every CPU repeats the first one's
	}
	return false
}

// fromMac reads a Mac's hardware model (`sysctl -n hw.model`). Macs since
// 2022 all read "Mac14,2", so those go by their battery: battery is the
// `ioreg -rc AppleSmartBattery` output, ok false when it could not be read.
func fromMac(model, battery string, ok bool) string {
	switch {
	case strings.HasPrefix(model, "MacBook"):
		return Laptop
	case strings.HasPrefix(model, "VirtualMac"), strings.HasPrefix(model, "VMware"), strings.HasPrefix(model, "Parallels"), strings.HasPrefix(model, "Xserve"):
		return Server
	case strings.HasPrefix(model, "Macmini"), strings.HasPrefix(model, "iMac"), strings.HasPrefix(model, "MacPro"):
		return Desktop
	}
	if !ok {
		return ""
	}
	for line := range strings.SplitSeq(battery, "\n") {
		key, value, _ := strings.Cut(line, "=")
		if strings.Trim(strings.TrimSpace(key), `"| `) == "BatteryInstalled" && strings.TrimSpace(value) == "Yes" {
			return Laptop
		}
	}
	return Desktop
}
