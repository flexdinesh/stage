//go:build !linux

package distro

func detect() string { return "" }
