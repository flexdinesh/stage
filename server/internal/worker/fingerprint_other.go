//go:build !linux && !darwin

package worker

func hostMachineID() string { return "" }
