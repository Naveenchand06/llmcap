//go:build linux

package hw

import (
	"os"
	"runtime"
)

// Detect inspects this Linux machine using /proc, /sys, nvidia-smi and rocm-smi.
func Detect() Info {
	return detectLinux(ExecRunner, os.DirFS("/"), runtime.NumCPU(), runtime.GOARCH)
}
