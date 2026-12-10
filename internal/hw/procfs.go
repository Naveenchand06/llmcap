package hw

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
)

// ParseMeminfo returns MemTotal and MemAvailable (in bytes) from
// /proc/meminfo. On kernels older than 3.14 without MemAvailable it
// approximates it as MemFree + Buffers + Cached and reports approx=true.
func ParseMeminfo(r io.Reader) (total, avail uint64, approx bool, err error) {
	vals := map[string]uint64{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		key, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		v, perr := strconv.ParseUint(f[0], 10, 64)
		if perr != nil {
			continue
		}
		if len(f) > 1 && f[1] == "kB" {
			v *= 1024
		}
		vals[key] = v
	}
	if err = sc.Err(); err != nil {
		return
	}
	total, ok := vals["MemTotal"]
	if !ok {
		return 0, 0, false, fmt.Errorf("meminfo: MemTotal missing")
	}
	if avail, ok = vals["MemAvailable"]; !ok {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
		approx = true
	}
	return total, avail, approx, nil
}

// CPUInfo is what we take from /proc/cpuinfo.
type CPUInfo struct {
	Model         string
	PhysicalCores int // 0 when the kernel does not expose topology
	Logical       int
}

// armParts names common Arm cores by "CPU part" (arm64 /proc/cpuinfo has no
// model name line).
var armParts = map[string]string{
	"0xd03": "Cortex-A53", "0xd05": "Cortex-A55", "0xd08": "Cortex-A72",
	"0xd0b": "Cortex-A76", "0xd0c": "Neoverse-N1", "0xd40": "Neoverse-V1",
	"0xd49": "Neoverse-N2", "0xd4f": "Neoverse-V2", "0xd8e": "Neoverse-N3",
}

// ParseCPUInfo parses /proc/cpuinfo for x86 and arm64 layouts.
func ParseCPUInfo(r io.Reader) (CPUInfo, error) {
	var ci CPUInfo
	cores := map[string]bool{}
	var physID, coreID, part, hardware string
	flush := func() {
		if coreID != "" {
			cores[physID+"/"+coreID] = true
		}
		physID, coreID = "", ""
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "processor":
			ci.Logical++
		case "model name":
			if ci.Model == "" {
				ci.Model = v
			}
		case "Model", "Hardware": // Raspberry Pi and some SoCs
			if hardware == "" {
				hardware = v
			}
		case "CPU part":
			if part == "" {
				part = v
			}
		case "physical id":
			physID = v
		case "core id":
			coreID = v
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return ci, err
	}
	if ci.Model == "" {
		switch {
		case hardware != "":
			ci.Model = hardware
		case armParts[part] != "":
			ci.Model = "Arm " + armParts[part]
		case part != "":
			ci.Model = "Arm CPU (part " + part + ")"
		default:
			ci.Model = "unknown CPU"
		}
	}
	ci.PhysicalCores = len(cores)
	return ci, nil
}

// detectLinux gathers Info from a filesystem rooted at "/" and a Runner.
func detectLinux(run Runner, fsys fs.FS, numCPU int, arch string) Info {
	info := Info{OS: "linux", Arch: arch, LogicalCores: numCPU}

	if f, err := fsys.Open("proc/cpuinfo"); err != nil {
		info.note("could not read /proc/cpuinfo: %v", err)
		info.CPUModel = "unknown CPU"
	} else {
		ci, perr := ParseCPUInfo(f)
		f.Close()
		if perr != nil {
			info.note("could not parse /proc/cpuinfo: %v", perr)
		}
		info.CPUModel = ci.Model
		info.PhysicalCores = ci.PhysicalCores
		if info.LogicalCores == 0 {
			info.LogicalCores = ci.Logical
		}
	}
	if info.PhysicalCores == 0 || info.PhysicalCores > info.LogicalCores {
		info.PhysicalCores = info.LogicalCores
	}

	if f, err := fsys.Open("proc/meminfo"); err != nil {
		info.note("could not read /proc/meminfo: %v; use --ram", err)
	} else {
		total, avail, approx, perr := ParseMeminfo(f)
		f.Close()
		if perr != nil {
			info.note("could not parse /proc/meminfo: %v; use --ram", perr)
		}
		info.RAMBytes, info.AvailableBytes = total, avail
		if approx {
			info.note("MemAvailable missing; approximated as MemFree+Buffers+Cached")
		}
	}

	info.GPUs = append(info.GPUs, detectNvidia(run, &info)...)
	info.GPUs = append(info.GPUs, detectAMD(run, fsys, &info)...)
	for i := range info.GPUs {
		info.GPUs[i].Index = i
	}
	return info
}
