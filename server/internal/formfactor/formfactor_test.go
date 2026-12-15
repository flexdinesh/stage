package formfactor

import "testing"

func TestFromLinux(t *testing.T) {
	const bare = "processor\t: 0\nflags\t\t: fpu vme sse2\n"
	const guest = "processor\t: 0\nflags\t\t: fpu vme hypervisor sse2\n"
	for name, tc := range map[string]struct {
		host linuxHost
		want string
	}{
		"laptop chassis":                       {linuxHost{CPUInfo: bare, Vendor: "System76", Product: "Lemur Pro", Chassis: "9", Battery: true}, Laptop},
		"convertible chassis":                  {linuxHost{Chassis: "31"}, Laptop},
		"tower":                                {linuxHost{Chassis: "7"}, Desktop},
		"mini PC":                              {linuxHost{Chassis: "35"}, Desktop},
		"tower on a UPS battery":               {linuxHost{Chassis: "3", Battery: true}, Desktop},
		"rack server":                          {linuxHost{Chassis: "23"}, Server},
		"container on a laptop":                {linuxHost{Contained: true, Chassis: "10", Battery: true}, Server},
		"x86 guest with a desktop chassis":     {linuxHost{CPUInfo: guest, Vendor: "Contoso", Chassis: "3"}, Server},
		"ARM guest named by its vendor":        {linuxHost{Vendor: "QEMU", Product: "KVM Virtual Machine", Chassis: "1"}, Server},
		"cloud guest named by its product":     {linuxHost{Vendor: "Google", Product: "Google Compute Engine", Chassis: "1"}, Server},
		"unknown chassis with a battery":       {linuxHost{Chassis: "2", Battery: true}, Laptop},
		"unknown chassis":                      {linuxHost{Chassis: "1"}, Server},
		"no DMI, as a board computer":          {linuxHost{}, Server},
		"a flag that only contains hypervisor": {linuxHost{CPUInfo: "flags : hypervisor_x\n", Chassis: "3"}, Desktop},
	} {
		if got := fromLinux(tc.host); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}

func TestFromMac(t *testing.T) {
	const installed = "+-o AppleSmartBattery  <class AppleSmartBattery>\n    {\n      \"BatteryInstalled\" = Yes\n      \"CycleCount\" = 41\n    }\n"
	const absent = "+-o AppleSmartBattery  <class AppleSmartBattery>\n    {\n      \"BatteryInstalled\" = No\n    }\n"
	for name, tc := range map[string]struct {
		model, battery string
		ok             bool
		want           string
	}{
		"MacBook":                         {"MacBookPro18,3", "", false, Laptop},
		"Mac mini":                        {"Macmini9,1", "", false, Desktop},
		"iMac":                            {"iMac21,1", "", true, Desktop},
		"Mac Pro":                         {"MacPro7,1", "", true, Desktop},
		"virtual Mac":                     {"VirtualMac2,1", "", true, Server},
		"newer model with a battery":      {"Mac14,2", installed, true, Laptop},
		"newer model without one":         {"Mac16,10", "", true, Desktop},
		"newer model, battery bay empty":  {"Mac14,3", absent, true, Desktop},
		"newer model, battery unreadable": {"Mac14,2", "", false, ""},
	} {
		if got := fromMac(tc.model, tc.battery, tc.ok); got != tc.want {
			t.Errorf("%s = %q, want %q", name, got, tc.want)
		}
	}
}
