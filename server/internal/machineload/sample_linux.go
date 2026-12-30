package machineload

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func (s *Sampler) read(now time.Time) Sample { return s.readLinux(os.ReadFile, now) }

// readLinux reads /proc, or the container's own cgroup where it sets a
// limit: /proc shows the whole host there. A cgroup's root has no limit
// files on a host, so a plain install always reads /proc.
func (s *Sampler) readLinux(file func(string) ([]byte, error), now time.Time) Sample {
	text := func(path string) string {
		b, _ := file(path)
		return string(b)
	}
	const cg = "/sys/fs/cgroup/"
	var out Sample

	host, cores := procStat(text("/proc/stat"))
	if quota := cpuQuota(text(cg + "cpu.max")); quota > 0 && (cores == 0 || quota < cores) {
		if usec, ok := keyed(text(cg+"cpu.stat"), "usage_usec"); ok {
			// Counters: CPU seconds used, against wall time times the limit.
			t := cpuTimes{busy: float64(usec) / 1e6, total: float64(now.UnixNano()) / 1e9 * quota, source: "cgroup"}
			if used, ok := s.used(t); ok {
				out.CPU = &CPU{UsedPercent: used, Cores: quota, StallPercent: stall(text(cg + "cpu.pressure"))}
			}
		}
	} else if host.total > 0 {
		if used, ok := s.used(host); ok {
			out.CPU = &CPU{UsedPercent: used, Cores: cores}
			if f := strings.Fields(text("/proc/loadavg")); len(f) > 0 {
				if load, err := strconv.ParseFloat(f[0], 64); err == nil {
					per := load / cores
					out.CPU.LoadPerCore = &per
				}
			}
		}
	}

	info := text("/proc/meminfo")
	total, okTotal := keyed(info, "MemTotal:")
	available, okAvailable := keyed(info, "MemAvailable:")
	if okTotal && okAvailable {
		out.Memory = &Memory{TotalBytes: total << 10, AvailableBytes: available << 10, StallPercent: stall(text("/proc/pressure/memory"))}
	}
	if limit, err := strconv.ParseUint(strings.TrimSpace(text(cg+"memory.max")), 10, 64); err == nil && limit > 0 && (out.Memory == nil || limit < out.Memory.TotalBytes) {
		if current, err := strconv.ParseUint(strings.TrimSpace(text(cg+"memory.current")), 10, 64); err == nil {
			// Inactive file cache is given back before anything stalls.
			cache, _ := keyed(text(cg+"memory.stat"), "inactive_file")
			used := min(current-min(cache, current), limit)
			free := limit - used
			if out.Memory != nil {
				free = min(free, out.Memory.AvailableBytes)
			}
			out.Memory = &Memory{TotalBytes: limit, AvailableBytes: free, Limited: true, StallPercent: stall(text(cg + "memory.pressure"))}
		}
	}
	return out
}

// procStat is /proc/stat's CPU counters over all cores, and the core count.
func procStat(stat string) (cpuTimes, float64) {
	t := cpuTimes{source: "proc"}
	cores := 0.0
	for line := range strings.Lines(stat) {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			cores++
			continue
		}
		// user nice system idle iowait irq softirq steal; guest time is
		// already in user.
		for i, v := range f[1:min(len(f), 9)] {
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return cpuTimes{}, 0
			}
			t.total += n
			if i != 3 && i != 4 {
				t.busy += n
			}
		}
	}
	if cores == 0 {
		return cpuTimes{}, 0
	}
	return t, cores
}

// cpuQuota is cgroup v2's cpu.max in cores; 0 without a limit.
func cpuQuota(max string) float64 {
	f := strings.Fields(max)
	if len(f) != 2 {
		return 0
	}
	quota, err := strconv.ParseFloat(f[0], 64) // "max": no limit
	period, err2 := strconv.ParseFloat(f[1], 64)
	if err != nil || err2 != nil || period <= 0 {
		return 0
	}
	return quota / period
}

// keyed is the number after key on its own line ("MemTotal:  123 kB").
func keyed(text, key string) (uint64, bool) {
	for line := range strings.Lines(text) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == key {
			n, err := strconv.ParseUint(f[1], 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// stall is a pressure file's "full" share over the last minute; nil when
// the kernel does not report it.
func stall(pressure string) *float64 {
	for line := range strings.Lines(pressure) {
		rest, ok := strings.CutPrefix(line, "full ")
		if !ok {
			continue
		}
		for _, f := range strings.Fields(rest) {
			if v, ok := strings.CutPrefix(f, "avg60="); ok {
				if n, err := strconv.ParseFloat(v, 64); err == nil {
					return &n
				}
			}
		}
	}
	return nil
}

// blockSize is the unit of Statfs's counts; Bsize is only the preferred
// transfer size, which differs on some FUSE and network filesystems.
func blockSize(st *syscall.Statfs_t) uint64 {
	if st.Frsize > 0 {
		return uint64(st.Frsize)
	}
	return uint64(st.Bsize)
}
