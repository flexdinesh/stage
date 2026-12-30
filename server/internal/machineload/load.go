package machineload

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/contract"
)

// Level is a machine's verdict.
type Level string

const (
	// Unknown: no recent reading (UnknownReason says why). Never room.
	Unknown Level = "unknown"
	// OK: the machine has room for work.
	OK Level = "ok"
	// Busy: full, but keeping up.
	Busy Level = "busy"
	// Overloaded: work is stalling, or memory or disk is nearly gone.
	Overloaded Level = "overloaded"
)

// rank orders levels; levels[rank(l)] is l.
var levels = [...]Level{OK, Busy, Overloaded}

func rank(l Level) int {
	for i, v := range levels {
		if v == l {
			return i
		}
	}
	return 0
}

// UnknownReason says why a machine's level is Unknown.
type UnknownReason string

const (
	// ReasonOffline: no reading within Fresh, and its worker is not connected.
	ReasonOffline UnknownReason = "offline"
	// ReasonCollecting: readings do not cover Settle yet.
	ReasonCollecting UnknownReason = "collecting"
	// ReasonUnsupported: its worker sends none (an older build, or a system
	// Stage cannot read).
	ReasonUnsupported UnknownReason = "unsupported"
)

// Resource is what a reason is about.
type Resource string

const (
	ResourceCPU    Resource = "cpu"
	ResourceMemory Resource = "memory"
	ResourceDisk   Resource = "disk"
)

const (
	// Interval is how often a machine is sampled (a worker's heartbeat).
	Interval = 15 * time.Second
	// Settle is how long a resource must stay at a level before the verdict
	// moves there, in either direction, so a spike or a dip changes nothing.
	Settle = time.Minute
	// Fresh is how old the newest sample may be before the verdict is
	// Unknown (the worker channel's own silence timeout).
	Fresh = 45 * time.Second
	// Keep is how much of its readings a machine keeps in memory. Longer
	// history is stored by the minute (Drain).
	Keep = time.Hour

	maxSamples = int(Keep/Interval) + 1
)

// Thresholds. Memory and disk take the smaller of a share and an amount: a
// share alone alarms on large machines with plenty left.
const (
	cpuFull       = 90 // percent used
	loadOver      = 2  // tasks wanting a core, per core
	cpuStallOver  = 40 // percent, containers held by a CPU limit
	memStallBusy  = 5  // percent
	memStallOver  = 10
	gib           = 1 << 30
	memBusyShare  = 0.15
	memBusyBytes  = 6 * gib
	memOverShare  = 0.05
	memOverBytes  = 2 * gib
	diskBusyShare = 0.10
	diskBusyBytes = 10 * gib
	diskOverShare = 0.02
	diskOverBytes = 2 * gib
)

// below reports whether left is under the smaller of share of total and bytes.
func below(left, total uint64, share float64, bytes uint64) bool {
	return float64(left) < min(share*float64(total), float64(bytes))
}

func cpuLevel(c *CPU) Level {
	switch {
	case c == nil || c.UsedPercent < cpuFull:
		return OK
	case c.LoadPerCore != nil && *c.LoadPerCore >= loadOver, c.StallPercent != nil && *c.StallPercent >= cpuStallOver:
		return Overloaded
	}
	return Busy
}

func memoryLevel(m *Memory) Level {
	stalled := func(at float64) bool { return m.StallPercent != nil && *m.StallPercent >= at }
	switch {
	case m == nil:
		return OK
	case m.Pressure == PressureCritical, below(m.AvailableBytes, m.TotalBytes, memOverShare, memOverBytes), stalled(memStallOver):
		return Overloaded
	case m.Pressure == PressureWarn, below(m.AvailableBytes, m.TotalBytes, memBusyShare, memBusyBytes), stalled(memStallBusy):
		return Busy
	}
	return OK
}

func diskLevel(d *Disk) Level {
	switch {
	case d == nil:
		return OK
	case below(d.FreeBytes, d.TotalBytes, diskOverShare, diskOverBytes):
		return Overloaded
	case below(d.FreeBytes, d.TotalBytes, diskBusyShare, diskBusyBytes):
		return Busy
	}
	return OK
}

// Reason is one resource above OK, with why in words.
type Reason struct {
	Resource Resource  `json:"resource"`
	Level    Level     `json:"level"`
	Message  string    `json:"message"`
	Since    time.Time `json:"since"`
}

// Load is a machine's verdict now, worst reason first, with the reading
// behind it: what is left is there for a rule that needs more than the
// level.
type Load struct {
	Level         Level         `json:"level"`
	UnknownReason UnknownReason `json:"unknownReason,omitempty"`
	Reasons       []Reason      `json:"reasons"`
	SampledAt     *time.Time    `json:"sampledAt,omitempty"`
	CPU           *CPU          `json:"cpu,omitempty"`
	Memory        *Memory       `json:"memory,omitempty"`
	Disk          *Disk         `json:"disk,omitempty"`
}

// Point is one reading of the last hour, with each resource's settled level.
type Point struct {
	At            time.Time `json:"at"`
	CPUPercent    *float64  `json:"cpuPercent"`
	MemoryPercent *float64  `json:"memoryPercent"`
	CPULevel      Level     `json:"cpuLevel"`
	MemoryLevel   Level     `json:"memoryLevel"`
}

// reading is a stored sample with each resource's level then: raw by itself,
// settled once Settle agreed.
type reading struct {
	at           time.Time
	sample       Sample
	raw, settled [3]Level
}

var resources = [...]Resource{ResourceCPU, ResourceMemory, ResourceDisk}

type history struct {
	readings []reading
	// since is when each resource's settled level began.
	since [3]time.Time
	// silent: the worker sent a heartbeat with no sample.
	silent bool
}

// Tracker keeps every machine's last hour in memory and answers for its
// load. A restart starts over, except for the minutes Drain gave to storage.
type Tracker struct {
	now func() time.Time

	mu       sync.Mutex
	machines map[int64]*history
	// minutes holds the readings not stored yet.
	minutes map[minuteKey]contract.LoadMinute
}

type minuteKey struct {
	machine int64
	at      time.Time
}

// NewTracker returns an empty Tracker; now is the clock (nil: time.Now).
func NewTracker(now func() time.Time) *Tracker {
	if now == nil {
		now = time.Now
	}
	return &Tracker{now: now, machines: map[int64]*history{}, minutes: map[minuteKey]contract.LoadMinute{}}
}

// Record stores a machine's sample, stamped with this server's clock; nil
// says the machine is alive but sends none.
func (t *Tracker) Record(machine int64, s *Sample) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := t.machines[machine]
	if h == nil {
		h = &history{}
		t.machines[machine] = h
	}
	var clean Sample
	if s != nil {
		clean = s.clean()
	}
	h.silent = clean.empty()
	if !h.silent {
		at := t.now().UTC()
		h.add(at, clean)
		t.count(minuteOf(machine, at, clean))
	}
}

// minuteOf is one sample as a stored minute.
func minuteOf(machine int64, at time.Time, s Sample) contract.LoadMinute {
	m := contract.LoadMinute{Machine: machine, At: at.Truncate(time.Minute)}
	if s.CPU != nil {
		m.CPU.Add(s.CPU.UsedPercent)
	}
	if s.Memory != nil {
		m.Memory.Add(usedPercent(s.Memory))
	}
	return m
}

func usedPercent(m *Memory) float64 {
	return 100 * float64(m.TotalBytes-m.AvailableBytes) / float64(m.TotalBytes)
}

func (t *Tracker) count(m contract.LoadMinute) {
	k := minuteKey{m.Machine, m.At}
	sum, ok := t.minutes[k]
	if !ok {
		t.minutes[k] = m
		return
	}
	sum.CPU.Merge(m.CPU)
	sum.Memory.Merge(m.Memory)
	t.minutes[k] = sum
}

// Drain hands over the minutes not stored yet; Restore takes them back when
// storing failed.
func (t *Tracker) Drain() []contract.LoadMinute {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := slices.Collect(maps.Values(t.minutes))
	clear(t.minutes)
	return out
}

// Restore puts drained minutes back.
func (t *Tracker) Restore(minutes []contract.LoadMinute) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, m := range minutes {
		t.count(m)
	}
}

// Pending is the machine's minutes not stored yet, in no order.
func (t *Tracker) Pending(machine int64) []contract.LoadMinute {
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []contract.LoadMinute
	for k, m := range t.minutes {
		if k.machine == machine {
			out = append(out, m)
		}
	}
	return out
}

// Forget drops a removed machine's history here; what is stored ages out.
func (t *Tracker) Forget(machine int64) {
	t.mu.Lock()
	delete(t.machines, machine)
	maps.DeleteFunc(t.minutes, func(k minuteKey, _ contract.LoadMinute) bool { return k.machine == machine })
	t.mu.Unlock()
}

func (h *history) add(at time.Time, s Sample) {
	r := reading{at: at, sample: s, raw: [3]Level{cpuLevel(s.CPU), memoryLevel(s.Memory), diskLevel(s.Disk)}, settled: [3]Level{OK, OK, OK}}
	if n := len(h.readings); n > 0 && at.Sub(h.readings[n-1].at) <= Fresh {
		r.settled = h.readings[n-1].settled
	}
	h.readings = append(h.readings, r)
	for len(h.readings) > maxSamples || at.Sub(h.readings[0].at) > Keep {
		h.readings = h.readings[1:]
	}
	from, ok := h.window()
	if !ok {
		return
	}
	last := &h.readings[len(h.readings)-1]
	for i := range resources {
		low, high := len(levels)-1, 0
		for _, w := range h.readings[from:] {
			low, high = min(low, rank(w.raw[i])), max(high, rank(w.raw[i]))
		}
		// Every reading in the window is at least low and at most high.
		next := levels[min(max(rank(last.settled[i]), low), high)]
		if next != last.settled[i] || h.since[i].IsZero() {
			last.settled[i], h.since[i] = next, h.readings[from].at
		}
	}
}

// window is where the last Settle of unbroken readings starts; false while
// they do not cover it.
func (h *history) window() (int, bool) {
	last := len(h.readings) - 1
	for i := last; i >= 0; i-- {
		if i < last && h.readings[i+1].at.Sub(h.readings[i].at) > Fresh {
			return 0, false
		}
		if h.readings[last].at.Sub(h.readings[i].at) >= Settle {
			return i, true
		}
	}
	return 0, false
}

// Load is the machine's verdict now. online: its worker is connected (the
// local machine always is).
func (t *Tracker) Load(machine int64, online bool) Load {
	t.mu.Lock()
	defer t.mu.Unlock()
	unknown := Load{Level: Unknown, UnknownReason: ReasonCollecting, Reasons: []Reason{}}
	if !online {
		unknown.UnknownReason = ReasonOffline
		return unknown
	}
	h := t.machines[machine]
	if h == nil {
		return unknown
	}
	if h.silent {
		unknown.UnknownReason = ReasonUnsupported
		return unknown
	}
	last := h.readings[len(h.readings)-1]
	if t.now().Sub(last.at) > Fresh {
		return unknown
	}
	at := last.at
	out := Load{Level: Unknown, UnknownReason: ReasonCollecting, Reasons: []Reason{}, SampledAt: &at, CPU: last.sample.CPU, Memory: last.sample.Memory, Disk: last.sample.Disk}
	if _, ok := h.window(); !ok {
		return out
	}
	out.Level, out.UnknownReason = OK, ""
	for want := len(levels) - 1; want > 0; want-- {
		for i, r := range resources {
			if rank(last.settled[i]) != want {
				continue
			}
			if out.Level == OK {
				out.Level = last.settled[i]
			}
			out.Reasons = append(out.Reasons, Reason{Resource: r, Level: last.settled[i], Message: message(r, last.settled[i], last.sample), Since: h.since[i]})
		}
	}
	return out
}

// History is the machine's last hour, oldest first.
func (t *Tracker) History(machine int64) []Point {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []Point{}
	h := t.machines[machine]
	if h == nil {
		return out
	}
	cut := t.now().Add(-Keep)
	for _, r := range h.readings {
		if r.at.Before(cut) {
			continue
		}
		p := Point{At: r.at, CPULevel: r.settled[0], MemoryLevel: r.settled[1]}
		if c := r.sample.CPU; c != nil {
			v := c.UsedPercent
			p.CPUPercent = &v
		}
		if m := r.sample.Memory; m != nil {
			v := usedPercent(m)
			p.MemoryPercent = &v
		}
		out = append(out, p)
	}
	return out
}

// message says why in words, with the amount that matters.
func message(r Resource, l Level, s Sample) string {
	switch {
	case r == ResourceCPU && l == Overloaded:
		return "CPU full, work is waiting"
	case r == ResourceCPU:
		return "CPU full, keeping up"
	case r == ResourceMemory && s.Memory != nil && !below(s.Memory.AvailableBytes, s.Memory.TotalBytes, memBusyShare, memBusyBytes):
		return "memory pressure, programs are waiting for memory"
	case r == ResourceMemory && s.Memory != nil:
		return "memory low, " + size(s.Memory.AvailableBytes) + " free"
	case r == ResourceDisk && s.Disk != nil:
		return "disk low, " + size(s.Disk.FreeBytes) + " free"
	}
	return string(r) + " " + string(l)
}

// size is bytes in GB (1024-based, as the OS tools print them), one decimal
// under 10.
func size(b uint64) string {
	gb := float64(b) / gib
	if gb < 10 {
		return fmt.Sprintf("%.1f GB", gb)
	}
	return fmt.Sprintf("%.0f GB", gb)
}
