package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Naveenchand06/llmcap/internal/hw"
)

func TestParseSize(t *testing.T) {
	tests := map[string]uint64{
		"24G": 24 << 30, "24g": 24 << 30, "24GB": 24 << 30, "24GiB": 24 << 30,
		"1.5T": 3 << 39, "512M": 512 << 20, "64k": 64 << 10, "1000": 1000,
	}
	for in, want := range tests {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "G", "abc", "-4G", "24X"} {
		if _, err := ParseSize(bad); err == nil {
			t.Errorf("ParseSize(%q) should fail", bad)
		}
	}
}

func TestParseCtx(t *testing.T) {
	tests := map[string]int{"64k": 65536, "64K": 65536, "1m": 1 << 20, "8192": 8192, "0.5k": 512}
	for in, want := range tests {
		if got, err := ParseCtx(in); err != nil || got != want {
			t.Errorf("ParseCtx(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "k", "0", "-1k", "abc", "100m"} {
		if _, err := ParseCtx(bad); err == nil {
			t.Errorf("ParseCtx(%q) should fail", bad)
		}
	}
}

func TestContexts(t *testing.T) {
	ctxs, ref := contexts(nil)
	if !reflect.DeepEqual(ctxs, []int{4096, 32768, 131072}) || ref != 32768 {
		t.Errorf("default: %v %d", ctxs, ref)
	}
	ctxs, ref = contexts([]int{65536, 4096})
	if !reflect.DeepEqual(ctxs, []int{4096, 32768, 65536, 131072}) || ref != 65536 {
		t.Errorf("custom: %v %d", ctxs, ref)
	}
}

func fakeM2Pro() hw.Info {
	return hw.Info{
		OS: "darwin", Arch: "arm64", CPUModel: "Apple M2 Pro", PhysicalCores: 12, PerfCores: 8, EfficiencyCore: 4,
		RAMBytes: 32 << 30, AppleSilicon: true, Chip: "M2 Pro",
		GPUUsableBytes: hw.DefaultGPUUsable(32 << 30), GPUUsableSource: "default: 2/3 of RAM",
		GPUs: []hw.GPU{{Vendor: "apple", Name: "Apple M2 Pro GPU", VRAMBytes: hw.DefaultGPUUsable(32 << 30), Unified: true}},
	}
}

func runCapture(t *testing.T, detect func() hw.Info, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb, detect)
	return out.String(), errb.String(), code
}

func TestRunMac(t *testing.T) {
	out, _, code := runCapture(t, fakeM2Pro, "--no-color")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"macOS (arm64)", "Apple M2 Pro, 12 cores (8P + 4E)",
		"32.0 GB unified, 21.3 GB GPU-usable (default: 2/3 of RAM)",
		"Apple M2 Pro GPU, unified memory, ~200 GB/s", "(GPU-usable unified memory)",
		"Best fit: ~", "(32K ctx, GPU, ~",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Partial offload") || strings.Contains(out, "CPU-only") {
		t.Error("Apple Silicon should only report GPU mode")
	}
}

func TestRunOverrides(t *testing.T) {
	// --ram on a Mac recomputes the GPU-usable share (3/4 above 36 GB).
	out, _, _ := runCapture(t, fakeM2Pro, "--json", "--ram", "64G")
	var r struct {
		Hardware struct {
			GPUUsable uint64 `json:"gpu_usable_bytes"`
		} `json:"hardware"`
		Budgets []struct {
			Bytes float64 `json:"bytes"`
		} `json:"budgets"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Hardware.GPUUsable != 48<<30 || r.Budgets[0].Bytes != 48<<30 {
		t.Errorf("got %+v", r)
	}

	// --vram on a GPU-less Linux box adds GPU and partial-offload modes.
	bare := func() hw.Info {
		return hw.Info{OS: "linux", Arch: "amd64", CPUModel: "x", RAMBytes: 16 << 30, AvailableBytes: 10 << 30}
	}
	out, _, _ = runCapture(t, bare, "--no-color", "--vram", "24G", "--quant", "q4_k_m", "--ctx", "64k")
	for _, want := range []string{"24.0 GB total (set by --vram)", "64K CTX", "Partial offload", "n/a", "(64K ctx, GPU)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Q8_0") {
		t.Error("--quant should limit rows")
	}
}

func TestRunFlagErrors(t *testing.T) {
	for _, args := range [][]string{{"--vram", "lots"}, {"--quant", "Q2_K"}, {"--ctx", "huge"}, {"extra"}, {"--bogus"}} {
		_, errOut, code := runCapture(t, fakeM2Pro, args...)
		if code != 2 || errOut == "" {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
	out, _, code := runCapture(t, fakeM2Pro, "--version")
	if code != 0 || !strings.HasPrefix(out, "llmcap ") {
		t.Errorf("--version: %q %d", out, code)
	}
	_, errOut, code := runCapture(t, fakeM2Pro, "--help")
	if code != 0 || !strings.Contains(errOut, "--vram SIZE") {
		t.Errorf("--help: %d %q", code, errOut)
	}
}

func TestRunCPUSpeedAndOverrideNotes(t *testing.T) {
	// A GPU-less laptop with measured RAM bandwidth gets a CPU-only speed.
	laptop := func() hw.Info {
		return hw.Info{OS: "linux", Arch: "amd64", CPUModel: "Intel Core Ultra 7", RAMBytes: 32 << 30,
			AvailableBytes: 24 << 30, RAMBandwidthGBps: 60}
	}
	out, _, _ := runCapture(t, laptop, "--no-color")
	for _, want := range []string{"~60 GB/s measured", "CPU-only", "CPU-only, ~"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| n/a") {
		t.Errorf("CPU-only speed should be known:\n%s", out)
	}

	// --vram 80G on a 3090 box: speed still comes from the 3090, so say so.
	rtx := func() hw.Info {
		return hw.Info{OS: "linux", Arch: "amd64", CPUModel: "x", RAMBytes: 64 << 30, AvailableBytes: 50 << 30,
			RAMBandwidthGBps: 50,
			GPUs:             []hw.GPU{{Vendor: "nvidia", Name: "NVIDIA GeForce RTX 3090", VRAMBytes: 24 << 30}}}
	}
	out, _, _ = runCapture(t, rtx, "--no-color", "--vram", "80G", "--ram", "128G")
	for _, want := range []string{
		"not of the card you set with --vram", "~936 GB/s",
		"not the machine you set with --ram", "Partial offload",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Partial offload now has a speed too.
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "Partial offload") && strings.HasSuffix(strings.TrimSpace(line), "n/a") {
			t.Errorf("partial offload speed should be known: %q", line)
		}
	}

	// Unknown Apple chip falls back to the measured figure, with a note.
	m9 := func() hw.Info {
		i := fakeM2Pro()
		i.Chip, i.CPUModel, i.RAMBandwidthGBps = "M9 Max", "Apple M9 Max", 300
		return i
	}
	out, _, _ = runCapture(t, m9, "--no-color")
	if !strings.Contains(out, "Apple M9 Max is not in the bandwidth table") || !strings.Contains(out, "GPU, ~") {
		t.Errorf("apple fallback missing:\n%s", out)
	}
}
