package machineload

import (
	"strconv"
	"strings"
)

// The parts of the macOS sampler that need no Mac to test.

// sumPercents adds ps's %cpu column, one core counting 100. ps averages each
// process over up to a minute.
func sumPercents(ps string) (float64, bool) {
	sum, any := 0.0, false
	for f := range strings.FieldsSeq(ps) {
		// Some locales print a decimal comma.
		n, err := strconv.ParseFloat(strings.Replace(f, ",", ".", 1), 64)
		if err != nil {
			return 0, false
		}
		sum, any = sum+n, true
	}
	return sum, any
}

// darwinPressure maps kern.memorystatus_vm_pressure_level.
func darwinPressure(level uint32) Pressure {
	switch level {
	case 1:
		return PressureNormal
	case 2:
		return PressureWarn
	case 4:
		return PressureCritical
	}
	return ""
}
