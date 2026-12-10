package hw

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// minDiscreteVRAM filters out APUs, whose amdgpu driver reports only a small
// BIOS carve-out as "VRAM".
const minDiscreteVRAM = 1 * GiB

// rocmJSON extracts the JSON object from rocm-smi output, which can be
// preceded or followed by WARNING lines on some versions.
func rocmJSON(out string) (map[string]map[string]any, error) {
	start, end := strings.Index(out, "{"), strings.LastIndex(out, "}")
	if start < 0 || end < start {
		return nil, errors.New("no JSON object in output")
	}
	var m map[string]map[string]any
	if err := json.Unmarshal([]byte(out[start:end+1]), &m); err != nil {
		return nil, err
	}
	return m, nil
}

// cardKeys returns the "cardN" keys sorted numerically (skipping "system").
func cardKeys(m map[string]map[string]any) []string {
	var keys []string
	for k := range m {
		if strings.HasPrefix(k, "card") {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(a, b int) bool {
		na, _ := strconv.Atoi(strings.TrimPrefix(keys[a], "card"))
		nb, _ := strconv.Atoi(strings.TrimPrefix(keys[b], "card"))
		return na < nb
	})
	return keys
}

// field looks up a key case-insensitively (rocm-smi has changed the
// capitalisation between releases) and returns it as a string.
func field(m map[string]any, names ...string) string {
	for _, want := range names {
		for k, v := range m {
			if strings.EqualFold(k, want) {
				return strings.TrimSpace(fmt.Sprint(v))
			}
		}
	}
	return ""
}

// ParseRocmSMIMem parses `rocm-smi --showmeminfo vram --json`, e.g.
//
//	{"card0": {"VRAM Total Memory (B)": "25753026560", "VRAM Total Used Memory (B)": "..."}}
//
// names (optional) maps card keys to product names from ParseRocmSMIProduct.
func ParseRocmSMIMem(out string, names map[string]string) ([]GPU, error) {
	m, err := rocmJSON(out)
	if err != nil {
		return nil, fmt.Errorf("rocm-smi: %w", err)
	}
	var gpus []GPU
	for _, card := range cardKeys(m) {
		total, err := strconv.ParseUint(field(m[card], "VRAM Total Memory (B)"), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("rocm-smi: %s: VRAM total: %w", card, err)
		}
		used, _ := strconv.ParseUint(field(m[card], "VRAM Total Used Memory (B)"), 10, 64)
		name := names[card]
		if name == "" {
			name = "AMD GPU (" + card + ")"
		}
		gpus = append(gpus, GPU{Vendor: "amd", Name: name, VRAMBytes: total, UsedBytes: used, Source: "rocm-smi"})
	}
	return gpus, nil
}

// ParseRocmSMIProduct parses `rocm-smi --showproductname --json` into a map of
// card key to product name.
func ParseRocmSMIProduct(out string) map[string]string {
	m, err := rocmJSON(out)
	if err != nil {
		return nil
	}
	names := map[string]string{}
	for _, card := range cardKeys(m) {
		if n := field(m[card], "Card Series", "Card SKU", "Device Name"); n != "" {
			names[card] = n
		}
	}
	return names
}

// SysfsAMDGPUs reads VRAM from the amdgpu driver's sysfs files, used when
// rocm-smi is not installed. fsys is rooted at "/".
func SysfsAMDGPUs(fsys fs.FS) ([]GPU, error) {
	matches, err := fs.Glob(fsys, "sys/class/drm/card*/device/mem_info_vram_total")
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	var gpus []GPU
	for _, p := range matches {
		dev := path.Dir(p)
		if v := readTrim(fsys, path.Join(dev, "vendor")); v != "" && v != "0x1002" {
			continue
		}
		total, err := strconv.ParseUint(readTrim(fsys, p), 10, 64)
		if err != nil {
			continue
		}
		used, _ := strconv.ParseUint(readTrim(fsys, path.Join(dev, "mem_info_vram_used")), 10, 64)
		card := path.Base(path.Dir(dev))
		name := readTrim(fsys, path.Join(dev, "product_name"))
		if name == "" {
			name = "AMD GPU (" + card + ")"
		}
		gpus = append(gpus, GPU{Vendor: "amd", Name: name, VRAMBytes: total, UsedBytes: used, Source: "sysfs"})
	}
	return gpus, nil
}

func readTrim(fsys fs.FS, name string) string {
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// detectAMD tries rocm-smi first, then sysfs.
func detectAMD(run Runner, fsys fs.FS, info *Info) []GPU {
	var gpus []GPU
	out, err := run("rocm-smi", "--showmeminfo", "vram", "--json")
	switch {
	case err == nil:
		var names map[string]string
		if pn, perr := run("rocm-smi", "--showproductname", "--json"); perr == nil {
			names = ParseRocmSMIProduct(string(pn))
		}
		gpus, err = ParseRocmSMIMem(string(out), names)
		if err != nil {
			info.note("could not parse rocm-smi output (%v); trying sysfs", err)
			gpus = nil
		}
	case errors.Is(err, ErrToolNotFound):
		// Common on machines without ROCm; sysfs is the fallback.
	default:
		info.note("rocm-smi failed (%v); trying sysfs", err)
	}
	if gpus == nil {
		gpus, _ = SysfsAMDGPUs(fsys)
		if gpus == nil && errors.Is(err, ErrToolNotFound) {
			info.note("rocm-smi not found and no AMD VRAM in sysfs; skipped AMD GPU detection")
		}
	}
	var kept []GPU
	for _, g := range gpus {
		if g.VRAMBytes < minDiscreteVRAM {
			info.note("ignored %s: %.1f GB VRAM looks like an integrated GPU", g.Name, float64(g.VRAMBytes)/GiB)
			continue
		}
		kept = append(kept, g)
	}
	return kept
}
