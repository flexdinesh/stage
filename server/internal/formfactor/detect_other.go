//go:build !linux && !darwin

package formfactor

func detect() string { return "" }
