package formfactor

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func detect() string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	model, err := exec.CommandContext(ctx, "/usr/sbin/sysctl", "-n", "hw.model").Output()
	if err != nil {
		return ""
	}
	battery, err := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-rc", "AppleSmartBattery").Output()
	return fromMac(strings.TrimSpace(string(model)), string(battery), err == nil)
}
