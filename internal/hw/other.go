//go:build !darwin && !linux

package hw

import "runtime"

// Detect is a stub on unsupported platforms: llmcap supports macOS and Linux.
// Use --ram and --vram to describe a machine by hand.
func Detect() Info {
	info := Info{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUModel: "unknown CPU"}
	info.note("%s is not supported yet; use --ram and --vram", runtime.GOOS)
	return info
}
