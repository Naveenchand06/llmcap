// Package hw inspects the local machine: CPU, memory and GPUs.
//
// Platform entry points live in darwin.go and linux.go (selected by build
// tags). The detection logic itself is written against two small seams, a
// Runner for shelling out and an fs.FS for /proc and /sys, so that it can be
// unit-tested on any OS with captured outputs from testdata/.
package hw

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// GiB is 2^30 bytes. All "GB" figures shown to users are GiB.
const GiB = 1 << 30

// GPU describes one detected GPU.
type GPU struct {
	Index     int    `json:"index"`
	Vendor    string `json:"vendor"` // "nvidia", "amd" or "apple"
	Name      string `json:"name"`
	VRAMBytes uint64 `json:"vram_bytes"`
	UsedBytes uint64 `json:"used_bytes,omitempty"`
	Unified   bool   `json:"unified_memory,omitempty"`
	Source    string `json:"source"` // nvidia-smi, rocm-smi, sysfs, sysctl, override
}

// Info is everything llmcap knows about the machine.
type Info struct {
	OS             string `json:"os"`
	Arch           string `json:"arch"`
	CPUModel       string `json:"cpu_model"`
	PhysicalCores  int    `json:"physical_cores,omitempty"`
	LogicalCores   int    `json:"logical_cores,omitempty"`
	PerfCores      int    `json:"performance_cores,omitempty"`
	EfficiencyCore int    `json:"efficiency_cores,omitempty"`

	RAMBytes       uint64 `json:"ram_bytes"`
	AvailableBytes uint64 `json:"available_bytes,omitempty"` // Linux MemAvailable
	// RAMBandwidthGBps is measured RAM read bandwidth (MeasureRAMBandwidth);
	// 0 = not measured.
	RAMBandwidthGBps float64 `json:"ram_bandwidth_gbps,omitempty"`

	AppleSilicon    bool   `json:"apple_silicon,omitempty"`
	Chip            string `json:"chip,omitempty"` // e.g. "M2 Pro"
	GPUUsableBytes  uint64 `json:"gpu_usable_bytes,omitempty"`
	GPUUsableSource string `json:"gpu_usable_source,omitempty"`

	GPUs []GPU `json:"gpus"`

	// VRAMOverride replaces the detected VRAM total (set by --vram).
	VRAMOverride uint64 `json:"vram_override_bytes,omitempty"`

	Notes []string `json:"notes,omitempty"`
}

// TotalVRAM is the memory available to the GPU(s) for model data: the sum of
// discrete VRAM, or the GPU-usable share of unified memory on Apple Silicon.
func (i Info) TotalVRAM() uint64 {
	if i.VRAMOverride > 0 {
		return i.VRAMOverride
	}
	if i.AppleSilicon {
		return i.GPUUsableBytes
	}
	var sum uint64
	for _, g := range i.GPUs {
		sum += g.VRAMBytes
	}
	return sum
}

// HasDiscreteGPU reports whether there is a non-unified GPU (or a --vram
// override standing in for one).
func (i Info) HasDiscreteGPU() bool {
	if i.AppleSilicon {
		return false
	}
	if i.VRAMOverride > 0 {
		return true
	}
	for _, g := range i.GPUs {
		if !g.Unified && g.VRAMBytes > 0 {
			return true
		}
	}
	return false
}

func (i *Info) note(format string, args ...any) {
	i.Notes = append(i.Notes, fmt.Sprintf(format, args...))
}

// DefaultGPUUsable applies macOS's default GPU wired-memory limit: roughly 2/3
// of RAM on machines with 36 GB or less, 3/4 above that.
func DefaultGPUUsable(ram uint64) uint64 {
	if ram <= 36*GiB {
		return ram / 3 * 2
	}
	return ram / 4 * 3
}

// Runner executes an external command and returns its stdout.
type Runner func(name string, args ...string) ([]byte, error)

// ErrToolNotFound is returned (wrapped) when a command is not on PATH.
var ErrToolNotFound = errors.New("not found in PATH")

// ExecRunner runs real commands with a timeout so a wedged driver tool can
// never hang llmcap.
func ExecRunner(name string, args ...string) ([]byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, ErrToolNotFound)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(string(out))
		}
		if len(msg) > 200 {
			msg = msg[:200] + "..."
		}
		if msg != "" {
			return out, fmt.Errorf("%s: %v: %s", name, err, msg)
		}
		return out, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}
