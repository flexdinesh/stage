// Package machineload reads how loaded a machine is and judges whether it
// has room for work (ADR 0038). A Sampler reads the host it runs on; a
// Tracker on the main server keeps each machine's last hour and holds the
// one verdict every reader (API, UI, CLI, agents) uses.
package machineload

import (
	"math"
	"sync"
	"time"
)

// Sample is one reading of a host. A nil part could not be read there.
type Sample struct {
	CPU    *CPU    `json:"cpu,omitempty"`
	Memory *Memory `json:"memory,omitempty"`
	Disk   *Disk   `json:"disk,omitempty"`
}

// CPU is processor use since the previous reading.
type CPU struct {
	// UsedPercent is of all cores together, 0 to 100.
	UsedPercent float64 `json:"usedPercent"`
	// Cores the host may use: a container's CPU limit can be a fraction.
	Cores float64 `json:"cores"`
	// LoadPerCore is the 1-minute load average over the cores (nil in a
	// container with a CPU limit, whose load average is its host's).
	LoadPerCore *float64 `json:"loadPerCore,omitempty"`
	// StallPercent is the share of the last minute in which every task
	// waited for CPU: a container held back by its CPU limit (nil elsewhere).
	StallPercent *float64 `json:"stallPercent,omitempty"`
}

// Memory is what programs can still get without swapping.
type Memory struct {
	TotalBytes     uint64 `json:"totalBytes"`
	AvailableBytes uint64 `json:"availableBytes"`
	// Limited: a container's memory limit, not the host's memory.
	Limited bool `json:"limited,omitempty"`
	// StallPercent is the share of the last minute in which every task
	// waited for memory (Linux pressure stall information; nil elsewhere).
	StallPercent *float64 `json:"stallPercent,omitempty"`
	// Pressure is the kernel's own verdict (macOS; "" elsewhere).
	Pressure Pressure `json:"pressure,omitempty"`
}

// Pressure is macOS's memory pressure level.
type Pressure string

const (
	PressureNormal   Pressure = "normal"
	PressureWarn     Pressure = "warn"
	PressureCritical Pressure = "critical"
)

// Disk is the fullest filesystem among the sampler's paths.
type Disk struct {
	TotalBytes uint64 `json:"totalBytes"`
	FreeBytes  uint64 `json:"freeBytes"`
}

// clean bounds a sample that came over the wire, so a worker cannot send
// numbers that make no sense.
func (s Sample) clean() Sample {
	percent := func(v float64) float64 {
		if math.IsNaN(v) {
			return 0
		}
		return min(max(v, 0), 100)
	}
	optional := func(p *float64, bound func(float64) float64) *float64 {
		if p == nil {
			return nil
		}
		v := bound(*p)
		return &v
	}
	var out Sample
	if c := s.CPU; c != nil && c.Cores > 0 {
		out.CPU = &CPU{UsedPercent: percent(c.UsedPercent), Cores: c.Cores, StallPercent: optional(c.StallPercent, percent),
			LoadPerCore: optional(c.LoadPerCore, func(v float64) float64 { return max(v, 0) })}
	}
	if m := s.Memory; m != nil && m.TotalBytes > 0 {
		out.Memory = &Memory{TotalBytes: m.TotalBytes, AvailableBytes: min(m.AvailableBytes, m.TotalBytes), Limited: m.Limited, StallPercent: optional(m.StallPercent, percent)}
		switch m.Pressure {
		case PressureNormal, PressureWarn, PressureCritical:
			out.Memory.Pressure = m.Pressure
		}
	}
	if d := s.Disk; d != nil && d.TotalBytes > 0 {
		out.Disk = &Disk{TotalBytes: d.TotalBytes, FreeBytes: min(d.FreeBytes, d.TotalBytes)}
	}
	return out
}

func (s Sample) empty() bool { return s.CPU == nil && s.Memory == nil && s.Disk == nil }

// Sampler reads the host it runs on. CPU use needs two readings, so the
// first sample may have none.
type Sampler struct {
	paths []string

	mu   sync.Mutex
	prev cpuTimes
}

// cpuTimes are cumulative counters in the platform's own unit: busy out of
// total. A zero total is no reading.
type cpuTimes struct {
	busy, total float64
	// source tells counters apart that must not be compared.
	source string
}

// NewSampler samples this host and the filesystems that hold paths (empty
// or missing ones are skipped).
func NewSampler(paths ...string) *Sampler {
	s := &Sampler{paths: paths}
	s.Sample()
	return s
}

// Sample reads the host now; nil when nothing can be read on this platform
// (or there is no sampler).
func (s *Sampler) Sample() *Sample {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.read(time.Now())
	out.Disk = fullestDisk(s.paths)
	if out.empty() {
		return nil
	}
	return &out
}

// used is the busy share between the previous reading and now, in percent.
func (s *Sampler) used(now cpuTimes) (float64, bool) {
	prev := s.prev
	s.prev = now
	if prev.total == 0 || prev.source != now.source || now.total <= prev.total || now.busy < prev.busy {
		return 0, false
	}
	return min(100*(now.busy-prev.busy)/(now.total-prev.total), 100), true
}

// fullestDisk is the filesystem with the smallest free share.
func fullestDisk(paths []string) *Disk {
	var out *Disk
	for _, p := range paths {
		if p == "" {
			continue
		}
		d, ok := diskAt(p)
		if !ok || d.TotalBytes == 0 {
			continue
		}
		if out == nil || float64(d.FreeBytes)/float64(d.TotalBytes) < float64(out.FreeBytes)/float64(out.TotalBytes) {
			out = &d
		}
	}
	return out
}
