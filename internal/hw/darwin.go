//go:build darwin

package hw

import "runtime"

// Detect inspects this Mac using sysctl.
func Detect() Info {
	return detectDarwin(ExecRunner, runtime.GOARCH)
}
