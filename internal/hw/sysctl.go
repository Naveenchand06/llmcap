package hw

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var appleChipRe = regexp.MustCompile(`\bM(\d+)(?:\s+(Pro|Max|Ultra))?\b`)

// ParseAppleChip extracts "M2 Pro" from a brand string like "Apple M2 Pro".
// It returns "" for Intel brand strings or Rosetta's "VirtualApple".
func ParseAppleChip(brand string) string {
	if !strings.Contains(brand, "Apple") {
		return ""
	}
	m := appleChipRe.FindStringSubmatch(brand)
	if m == nil {
		return ""
	}
	if m[2] != "" {
		return "M" + m[1] + " " + m[2]
	}
	return "M" + m[1]
}

// sysctl returns the trimmed value of `sysctl -n key`.
func sysctl(run Runner, key string) (string, error) {
	out, err := run("sysctl", "-n", key)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func sysctlUint(run Runner, key string) (uint64, error) {
	s, err := sysctl(run, key)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(s, 10, 64)
}

// detectDarwin gathers Info using sysctl. goarch is runtime.GOARCH; an amd64
// binary under Rosetta is still recognised as Apple Silicon via
// hw.optional.arm64.
func detectDarwin(run Runner, goarch string) Info {
	info := Info{OS: "darwin", Arch: goarch}

	if _, err := run("sysctl", "-n", "hw.memsize"); errors.Is(err, ErrToolNotFound) {
		info.note("sysctl not found; hardware unknown, use --ram/--vram")
		info.CPUModel = "unknown CPU"
		return info
	}

	if brand, err := sysctl(run, "machdep.cpu.brand_string"); err == nil && brand != "" {
		info.CPUModel = brand
	} else {
		info.CPUModel = "unknown CPU"
	}

	p0, err0 := sysctlUint(run, "hw.perflevel0.physicalcpu")
	p1, err1 := sysctlUint(run, "hw.perflevel1.physicalcpu")
	if err0 == nil && p0 > 0 {
		info.PerfCores = int(p0)
		if err1 == nil {
			info.EfficiencyCore = int(p1)
		}
		info.PhysicalCores = int(p0 + p1)
	} else if n, err := sysctlUint(run, "hw.physicalcpu"); err == nil {
		info.PhysicalCores = int(n)
	}
	if n, err := sysctlUint(run, "hw.logicalcpu"); err == nil {
		info.LogicalCores = int(n)
	}

	if ram, err := sysctlUint(run, "hw.memsize"); err == nil {
		info.RAMBytes = ram
	} else {
		info.note("could not read hw.memsize: %v; use --ram", err)
	}

	if v, err := sysctl(run, "hw.optional.arm64"); err == nil {
		info.AppleSilicon = v == "1"
	} else {
		info.AppleSilicon = goarch == "arm64"
	}
	if !info.AppleSilicon {
		return info
	}

	info.Chip = ParseAppleChip(info.CPUModel)
	if info.Chip == "" {
		info.note("could not identify Apple chip from %q (running under Rosetta?); bandwidth unknown", info.CPUModel)
	}

	if mb, err := sysctlUint(run, "iogpu.wired_limit_mb"); err == nil && mb > 0 {
		info.GPUUsableBytes = mb << 20
		info.GPUUsableSource = "iogpu.wired_limit_mb"
	} else {
		info.GPUUsableBytes = DefaultGPUUsable(info.RAMBytes)
		info.GPUUsableSource = defaultRuleName(info.RAMBytes)
	}

	name := "Apple GPU"
	if info.Chip != "" {
		name = "Apple " + info.Chip + " GPU"
	}
	info.GPUs = []GPU{{
		Vendor: "apple", Name: name, VRAMBytes: info.GPUUsableBytes,
		Unified: true, Source: "sysctl",
	}}
	return info
}

func defaultRuleName(ram uint64) string {
	if ram <= 36*GiB {
		return "default: 2/3 of RAM"
	}
	return "default: 3/4 of RAM"
}

// ApplyGPUUsable sets the Apple GPU-usable share and keeps the GPU entry in
// step. Used for --ram/--vram overrides.
func (i *Info) ApplyGPUUsable(bytes uint64, source string) {
	i.GPUUsableBytes = bytes
	i.GPUUsableSource = source
	for k := range i.GPUs {
		if i.GPUs[k].Unified {
			i.GPUs[k].VRAMBytes = bytes
		}
	}
}

// RecomputeGPUUsable reapplies the default rule after RAM was overridden.
func (i *Info) RecomputeGPUUsable() {
	i.ApplyGPUUsable(DefaultGPUUsable(i.RAMBytes), defaultRuleName(i.RAMBytes)+" (from --ram)")
}
