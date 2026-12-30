package machineload

import (
	"io/fs"
	"math"
	"testing"
	"time"
)

const cgroup = "/sys/fs/cgroup/"

func host(busy, idle string) map[string]string {
	return map[string]string{
		"/proc/stat":            "cpu  " + busy + " 0 0 " + idle + " 0 0 0 0 0 0\ncpu0 1 0 0 1 0\ncpu1 1 0 0 1 0\nintr 5\n",
		"/proc/loadavg":         "3.00 2.00 1.00 1/1215 1342496\n",
		"/proc/meminfo":         "MemTotal:       16777216 kB\nMemFree:          100 kB\nMemAvailable:    8388608 kB\n",
		"/proc/pressure/memory": "some avg10=0.61 avg60=1.04 avg300=0.70 total=10\nfull avg10=0.59 avg60=0.93 avg300=0.62 total=9\n",
	}
}

func with(files map[string]string, more map[string]string) map[string]string {
	for k, v := range more {
		files[k] = v
	}
	return files
}

func reader(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := files[p]; ok {
			return []byte(v), nil
		}
		return nil, fs.ErrNotExist
	}
}

func TestReadLinuxHost(t *testing.T) {
	s := &Sampler{}
	now := time.Now()
	if got := s.readLinux(reader(host("100", "900")), now); got.CPU != nil {
		t.Fatalf("CPU from one reading: %+v", got.CPU)
	}
	got := s.readLinux(reader(host("175", "925")), now.Add(Interval))
	if got.CPU == nil || got.CPU.UsedPercent != 75 || got.CPU.Cores != 2 || *got.CPU.LoadPerCore != 1.5 || got.CPU.StallPercent != nil {
		t.Fatalf("cpu %+v", got.CPU)
	}
	if m := got.Memory; m == nil || m.TotalBytes != 16*gb || m.AvailableBytes != 8*gb || m.Limited || *m.StallPercent != 0.93 {
		t.Fatalf("memory %+v", m)
	}
}

// A container with limits is judged by them, not by its host.
func TestReadLinuxContainerLimits(t *testing.T) {
	limits := func(usage string) map[string]string {
		return with(host("100", "900"), map[string]string{
			cgroup + "cpu.max":         "50000 100000\n",
			cgroup + "cpu.stat":        "usage_usec " + usage + "\nuser_usec 1\n",
			cgroup + "cpu.pressure":    "some avg10=0 avg60=80.00 avg300=0 total=1\nfull avg10=0 avg60=61.50 avg300=0 total=1\n",
			cgroup + "memory.max":      "2147483648\n",
			cgroup + "memory.current":  "1610612736\n",
			cgroup + "memory.stat":     "anon 1\ninactive_file 536870912\n",
			cgroup + "memory.pressure": "full avg10=0 avg60=2.50 avg300=0 total=1\n",
		})
	}
	s := &Sampler{}
	now := time.Unix(1_800_000_000, 0)
	s.readLinux(reader(limits("1000000")), now)
	// 5s of CPU in 15s of half a core's 7.5s.
	got := s.readLinux(reader(limits("6000000")), now.Add(15*time.Second))
	if got.CPU == nil || math.Abs(got.CPU.UsedPercent-66.7) > 0.1 || got.CPU.Cores != 0.5 || got.CPU.LoadPerCore != nil || *got.CPU.StallPercent != 61.5 {
		t.Fatalf("cpu %+v", got.CPU)
	}
	if m := got.Memory; m == nil || m.TotalBytes != 2*gb || m.AvailableBytes != gb || !m.Limited || *m.StallPercent != 2.5 {
		t.Fatalf("memory %+v", m)
	}
	// "max": no limit, so the host's numbers.
	s = &Sampler{}
	got = s.readLinux(reader(with(host("1", "1"), map[string]string{cgroup + "memory.max": "max\n", cgroup + "memory.current": "5\n", cgroup + "cpu.max": "max 100000\n"})), now)
	if got.Memory == nil || got.Memory.Limited || got.Memory.TotalBytes != 16*gb {
		t.Fatalf("memory %+v", got.Memory)
	}
}

func TestSamplerReadsThisHost(t *testing.T) {
	s := NewSampler(t.TempDir(), "", "/no/such/path")
	time.Sleep(50 * time.Millisecond)
	got := s.Sample()
	if got == nil || got.Memory == nil || got.Memory.AvailableBytes == 0 || got.Disk == nil || got.Disk.TotalBytes == 0 {
		t.Fatalf("%+v", got)
	}
}
