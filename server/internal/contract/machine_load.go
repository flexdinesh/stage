package contract

import "time"

// LoadSum adds up a machine's readings of one resource, in percent used.
type LoadSum struct {
	Sum   float64
	Count int
	Peak  float64
}

// Add counts one reading.
func (s *LoadSum) Add(percent float64) { s.Merge(LoadSum{Sum: percent, Count: 1, Peak: percent}) }

// Merge counts o's readings too.
func (s *LoadSum) Merge(o LoadSum) {
	s.Sum, s.Count, s.Peak = s.Sum+o.Sum, s.Count+o.Count, max(s.Peak, o.Peak)
}

// LoadMinute is a machine's readings in the minute from At: the grain load
// history is stored in.
type LoadMinute struct {
	Machine     int64
	At          time.Time
	CPU, Memory LoadSum
}

// LoadBucket is a machine's load from At until the next bucket's At, for
// GET /api/machines/{id}/load/history. A percent is null without readings.
type LoadBucket struct {
	At            time.Time `json:"at"`
	CPUPercent    *float64  `json:"cpuPercent"`
	CPUPeak       *float64  `json:"cpuPeak"`
	MemoryPercent *float64  `json:"memoryPercent"`
	MemoryPeak    *float64  `json:"memoryPeak"`
	// Runs is the most tasks that ran there at once, of those the caller sees.
	Runs int `json:"runs"`
}
