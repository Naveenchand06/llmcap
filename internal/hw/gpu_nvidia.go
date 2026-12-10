package hw

import (
	"bufio"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// nvidiaArgs is the exact nvidia-smi invocation; values come back in MiB.
var nvidiaArgs = []string{"--query-gpu=name,memory.total,memory.used", "--format=csv,noheader,nounits"}

// ParseNvidiaSMI parses the CSV output of
//
//	nvidia-smi --query-gpu=name,memory.total,memory.used --format=csv,noheader,nounits
//
// Each line is "name, total_MiB, used_MiB". Fields reported as "[N/A]" or
// "[Not Supported]" (e.g. on unified-memory parts such as GB10) parse as 0.
// The name is taken as everything before the last two commas, so a name that
// contains a comma still parses.
func ParseNvidiaSMI(out string) ([]GPU, error) {
	var gpus []GPU
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			return nil, fmt.Errorf("nvidia-smi: unexpected line %q", line)
		}
		n := len(parts)
		name := strings.TrimSpace(strings.Join(parts[:n-2], ","))
		total, err := parseMiB(parts[n-2])
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi: memory.total in %q: %w", line, err)
		}
		used, err := parseMiB(parts[n-1])
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi: memory.used in %q: %w", line, err)
		}
		gpus = append(gpus, GPU{
			Index:     len(gpus),
			Vendor:    "nvidia",
			Name:      name,
			VRAMBytes: total,
			UsedBytes: used,
			Source:    "nvidia-smi",
		})
	}
	return gpus, sc.Err()
}

func parseMiB(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[") { // [N/A], [Not Supported]
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return uint64(v * (1 << 20)), nil
}

// detectNvidia queries nvidia-smi. Missing tool or errors become notes.
func detectNvidia(run Runner, info *Info) []GPU {
	out, err := run("nvidia-smi", nvidiaArgs...)
	if err != nil {
		if errors.Is(err, ErrToolNotFound) {
			info.note("nvidia-smi not found; skipped NVIDIA GPU detection")
		} else {
			info.note("nvidia-smi failed (%v); skipped NVIDIA GPU detection", err)
		}
		return nil
	}
	gpus, err := ParseNvidiaSMI(string(out))
	if err != nil {
		info.note("could not parse nvidia-smi output: %v", err)
		return nil
	}
	for _, g := range gpus {
		if g.VRAMBytes == 0 {
			info.note("%s reports no dedicated VRAM (unified memory?); use --vram to set a budget", g.Name)
		}
	}
	return gpus
}
