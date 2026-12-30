//go:build !linux && !darwin

package machineload

import "time"

func (s *Sampler) read(time.Time) Sample { return Sample{} }

func diskAt(string) (Disk, bool) { return Disk{}, false }
