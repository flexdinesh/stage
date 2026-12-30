package machineload

import (
	"context"
	"encoding/binary"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// read uses sysctls and ps: the Mach calls behind Activity Monitor need cgo,
// which release builds do not use.
func (s *Sampler) read(time.Time) Sample {
	var out Sample
	cores := float64(runtime.NumCPU())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if b, err := exec.CommandContext(ctx, "/bin/ps", "-A", "-o", "%cpu=").Output(); err == nil {
		if sum, ok := sumPercents(string(b)); ok {
			out.CPU = &CPU{UsedPercent: min(sum/cores, 100), Cores: cores}
			// struct loadavg: three fixed-point averages, then their scale.
			if raw, err := unix.SysctlRaw("vm.loadavg"); err == nil && len(raw) >= 24 {
				if scale := binary.LittleEndian.Uint64(raw[16:24]); scale > 0 {
					per := float64(binary.LittleEndian.Uint32(raw[:4])) / float64(scale) / cores
					out.CPU.LoadPerCore = &per
				}
			}
		}
	}
	total, err := unix.SysctlUint64("hw.memsize")
	free, err2 := unix.SysctlUint32("kern.memorystatus_level") // percent free, as memory_pressure(1) prints it
	if err == nil && err2 == nil && free <= 100 {
		out.Memory = &Memory{TotalBytes: total, AvailableBytes: total / 100 * uint64(free)}
		if level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
			out.Memory.Pressure = darwinPressure(level)
		}
	}
	return out
}

func blockSize(st *syscall.Statfs_t) uint64 { return uint64(st.Bsize) }
