package machineload

import (
	"testing"
	"time"
)

const gb = uint64(1 << 30)

func ptr[T any](v T) *T { return &v }

// healthy is a 14-core, 38 GB laptop with an 82% full disk.
func healthy() Sample {
	return Sample{
		CPU:    &CPU{UsedPercent: 12, Cores: 14, LoadPerCore: ptr(0.1)},
		Memory: &Memory{TotalBytes: 38 * gb, AvailableBytes: 32 * gb, StallPercent: ptr(0.0)},
		Disk:   &Disk{TotalBytes: 931 * gb, FreeBytes: 146 * gb},
	}
}

func TestLevels(t *testing.T) {
	mem := func(total, available uint64) *Memory { return &Memory{TotalBytes: total, AvailableBytes: available} }
	for name, c := range map[string]struct{ got, want Level }{
		"cpu spare":                      {cpuLevel(&CPU{UsedPercent: 60, Cores: 4, LoadPerCore: ptr(5.0)}), OK},
		"cpu full, a build":              {cpuLevel(&CPU{UsedPercent: 99, Cores: 14, LoadPerCore: ptr(1.2)}), Busy},
		"cpu full, twice the work":       {cpuLevel(&CPU{UsedPercent: 99, Cores: 14, LoadPerCore: ptr(2.4)}), Overloaded},
		"container at its CPU limit":     {cpuLevel(&CPU{UsedPercent: 100, Cores: 2, StallPercent: ptr(12.0)}), Busy},
		"container stalled at its limit": {cpuLevel(&CPU{UsedPercent: 100, Cores: 2, StallPercent: ptr(55.0)}), Overloaded},
		"memory plenty":                  {memoryLevel(mem(38*gb, 32*gb)), OK},
		"memory tight":                   {memoryLevel(mem(38*gb, 4*gb)), Busy},
		"memory nearly gone":             {memoryLevel(mem(38*gb, gb)), Overloaded},
		"large machine, 6% left":         {memoryLevel(mem(256*gb, 15*gb)), OK},
		"memory stalling":                {memoryLevel(&Memory{TotalBytes: 38 * gb, AvailableBytes: 20 * gb, StallPercent: ptr(14.0)}), Overloaded},
		"macOS warns":                    {memoryLevel(&Memory{TotalBytes: 16 * gb, AvailableBytes: 8 * gb, Pressure: PressureWarn}), Busy},
		"macOS critical":                 {memoryLevel(&Memory{TotalBytes: 16 * gb, AvailableBytes: 8 * gb, Pressure: PressureCritical}), Overloaded},
		"disk 82% full, 146 GB left":     {diskLevel(healthy().Disk), OK},
		"small volume, a fifth left":     {diskLevel(&Disk{TotalBytes: 10 * gb, FreeBytes: 2 * gb}), OK},
		"disk low":                       {diskLevel(&Disk{TotalBytes: 931 * gb, FreeBytes: 8 * gb}), Busy},
		"disk nearly gone":               {diskLevel(&Disk{TotalBytes: 931 * gb, FreeBytes: gb}), Overloaded},
		"unread parts":                   {memoryLevel(nil), OK},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s, want %s", name, c.got, c.want)
		}
	}
}

// clock drives a tracker one interval at a time.
type clock struct {
	at time.Time
	*Tracker
}

func newClock() *clock {
	c := &clock{at: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)}
	c.Tracker = NewTracker(func() time.Time { return c.at })
	return c
}

func (c *clock) feed(s Sample, n int) {
	for range n {
		c.at = c.at.Add(Interval)
		c.Record(1, &s)
	}
}

func TestVerdictNeedsAMinuteBothWays(t *testing.T) {
	c := newClock()
	if got := c.Load(1, true); got.Level != Unknown || got.UnknownReason != ReasonCollecting {
		t.Fatalf("no reading: %+v", got)
	}
	c.feed(healthy(), 4)
	if got := c.Load(1, true); got.Level != Unknown || got.UnknownReason != ReasonCollecting || got.Memory == nil {
		t.Fatalf("45s of readings: %+v", got)
	}
	c.feed(healthy(), 1)
	if got := c.Load(1, true); got.Level != OK || len(got.Reasons) != 0 {
		t.Fatalf("a minute of readings: %+v", got)
	}

	low := healthy()
	low.Memory = &Memory{TotalBytes: 38 * gb, AvailableBytes: gb + gb/5}
	c.feed(low, 4)
	if got := c.Load(1, true); got.Level != OK {
		t.Fatalf("a spike changed the verdict: %+v", got)
	}
	began := c.at.Add(-3 * Interval)
	c.feed(low, 1)
	got := c.Load(1, true)
	if got.Level != Overloaded || len(got.Reasons) != 1 || got.Reasons[0].Resource != ResourceMemory || got.Reasons[0].Message != "memory low, 1.2 GB free" || !got.Reasons[0].Since.Equal(began) {
		t.Fatalf("a minute low: %+v, want since %s", got, began)
	}
	// One good reading does not clear it, a minute of them does.
	c.feed(healthy(), 1)
	if got := c.Load(1, true); got.Level != Overloaded {
		t.Fatalf("a dip cleared it: %+v", got)
	}
	c.feed(healthy(), 4)
	if got := c.Load(1, true); got.Level != OK {
		t.Fatalf("a minute later: %+v", got)
	}
}

func TestWorstReasonLeads(t *testing.T) {
	c := newClock()
	s := healthy()
	s.CPU = &CPU{UsedPercent: 97, Cores: 14, LoadPerCore: ptr(1.0)}
	s.Memory.AvailableBytes = gb
	c.feed(s, 5)
	got := c.Load(1, true)
	if got.Level != Overloaded || len(got.Reasons) != 2 || got.Reasons[0].Resource != ResourceMemory || got.Reasons[1].Level != Busy {
		t.Fatalf("%+v", got)
	}
}

// A machine Stage cannot see is never reported as having room.
func TestUnseenMachineIsUnknown(t *testing.T) {
	c := newClock()
	c.feed(healthy(), 5)
	if got := c.Load(1, false); got.Level != Unknown || got.UnknownReason != ReasonOffline || got.Memory != nil {
		t.Fatalf("offline: %+v", got)
	}
	c.at = c.at.Add(Fresh + time.Second)
	if got := c.Load(1, true); got.Level != Unknown {
		t.Fatalf("stale: %+v", got)
	}
	// Readings from before the gap do not count toward the minute.
	c.feed(healthy(), 1)
	if got := c.Load(1, true); got.Level != Unknown || got.UnknownReason != ReasonCollecting {
		t.Fatalf("back: %+v", got)
	}
	c.Record(1, nil)
	if got := c.Load(1, true); got.UnknownReason != ReasonUnsupported {
		t.Fatalf("a heartbeat without load: %+v", got)
	}
	c.Forget(1)
	if got := c.History(1); len(got) != 0 {
		t.Fatalf("removed: %d points", len(got))
	}
}

func TestHistoryKeepsAnHour(t *testing.T) {
	c := newClock()
	c.feed(healthy(), 3*maxSamples)
	got := c.History(1)
	if len(got) != maxSamples || c.at.Sub(got[0].At) != Keep {
		t.Fatalf("%d points from %s ago", len(got), c.at.Sub(got[0].At))
	}
	if p := got[0]; p.CPUPercent == nil || *p.CPUPercent != 12 || p.MemoryPercent == nil || int(*p.MemoryPercent) != 15 {
		t.Fatalf("point %+v", p)
	}
}

func TestWorkerNumbersAreBounded(t *testing.T) {
	got := Sample{CPU: &CPU{UsedPercent: 900, Cores: 4}, Memory: &Memory{TotalBytes: 10, AvailableBytes: 20, Pressure: "odd"}, Disk: &Disk{}}.clean()
	if got.CPU.UsedPercent != 100 || got.Memory.AvailableBytes != 10 || got.Memory.Pressure != "" || got.Disk != nil {
		t.Fatalf("%+v %+v %+v", got.CPU, got.Memory, got.Disk)
	}
}

func TestDarwinParts(t *testing.T) {
	if sum, ok := sumPercents(" 12.5\n  0.0\n 101,3\n"); !ok || sum != 113.8 {
		t.Fatalf("sum %v %v", sum, ok)
	}
	if _, ok := sumPercents(""); ok {
		t.Fatal("no processes read as a reading")
	}
	if darwinPressure(1) != PressureNormal || darwinPressure(2) != PressureWarn || darwinPressure(4) != PressureCritical || darwinPressure(0) != "" {
		t.Fatal("pressure levels")
	}
}

func TestMinutes(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 10, 0, time.UTC)
	tr := NewTracker(func() time.Time { return now })
	record := func(cpu float64) {
		s := healthy()
		s.CPU.UsedPercent = cpu
		tr.Record(2, &s)
		now = now.Add(Interval)
	}
	for _, cpu := range []float64{10, 20, 60, 90} { // 09:00:10, :25, :40, :55
		record(cpu)
	}
	record(50) // 09:01:10
	tr.Record(3, nil)
	got := tr.Drain()
	if len(got) != 2 || len(tr.Pending(2)) != 0 {
		t.Fatalf("drained %+v", got)
	}
	tr.Restore(got)
	record(70) // 09:01:25
	byMinute := map[int]float64{}
	for _, m := range tr.Pending(2) {
		byMinute[m.At.Minute()] = m.CPU.Sum / float64(m.CPU.Count)
		if m.At.Second() != 0 || m.Memory.Count != m.CPU.Count {
			t.Fatalf("minute %+v", m)
		}
	}
	if len(byMinute) != 2 || byMinute[0] != 45 || byMinute[1] != 60 {
		t.Fatalf("averages %v", byMinute)
	}
	if tr.Forget(2); len(tr.Drain()) != 0 {
		t.Fatal("a removed machine keeps minutes")
	}
}
