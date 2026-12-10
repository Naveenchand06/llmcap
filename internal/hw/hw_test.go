package hw

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseMeminfo(t *testing.T) {
	tests := []struct {
		file       string
		total      uint64
		avail      uint64
		wantApprox bool
	}{
		{"meminfo_vm.txt", 4015952 * 1024, 2041768 * 1024, false},
		{"meminfo_old_kernel.txt", 16314500 * 1024, (2048000 + 512000 + 4096000) * 1024, true},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			total, avail, approx, err := ParseMeminfo(strings.NewReader(readTestdata(t, tt.file)))
			if err != nil {
				t.Fatal(err)
			}
			if total != tt.total || avail != tt.avail || approx != tt.wantApprox {
				t.Errorf("got total=%d avail=%d approx=%v, want %d %d %v", total, avail, approx, tt.total, tt.avail, tt.wantApprox)
			}
		})
	}
	if _, _, _, err := ParseMeminfo(strings.NewReader("garbage\n")); err == nil {
		t.Error("expected error for meminfo without MemTotal")
	}
}

func TestParseCPUInfo(t *testing.T) {
	tests := []struct {
		file     string
		model    string
		physical int
		logical  int
	}{
		{"cpuinfo_vm_x86.txt", "QEMU Virtual CPU version 2.5+", 2, 2},
		{"cpuinfo_smt_x86.txt", "AMD Ryzen 9 7950X 16-Core Processor", 2, 4},
		{"cpuinfo_arm64_graviton.txt", "Arm Neoverse-V1", 0, 2},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			ci, err := ParseCPUInfo(strings.NewReader(readTestdata(t, tt.file)))
			if err != nil {
				t.Fatal(err)
			}
			if ci.Model != tt.model || ci.PhysicalCores != tt.physical || ci.Logical != tt.logical {
				t.Errorf("got %+v, want model=%q physical=%d logical=%d", ci, tt.model, tt.physical, tt.logical)
			}
		})
	}
}

func TestParseNvidiaSMI(t *testing.T) {
	const mib = 1 << 20
	tests := []struct {
		file  string
		names []string
		vram  []uint64
		used  []uint64
	}{
		{"nvidia_smi_single.txt", []string{"NVIDIA GeForce RTX 4090"}, []uint64{24564 * mib}, []uint64{1203 * mib}},
		{"nvidia_smi_multi.txt",
			[]string{"NVIDIA GeForce RTX 3090", "NVIDIA GeForce RTX 3090", "NVIDIA A100-SXM4-80GB"},
			[]uint64{24576 * mib, 24576 * mib, 81920 * mib},
			[]uint64{15 * mib, 312 * mib, 0}},
		{"nvidia_smi_unified.txt", []string{"NVIDIA GB10"}, []uint64{0}, []uint64{0}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			gpus, err := ParseNvidiaSMI(readTestdata(t, tt.file))
			if err != nil {
				t.Fatal(err)
			}
			if len(gpus) != len(tt.names) {
				t.Fatalf("got %d GPUs, want %d", len(gpus), len(tt.names))
			}
			for i, g := range gpus {
				if g.Name != tt.names[i] || g.VRAMBytes != tt.vram[i] || g.UsedBytes != tt.used[i] || g.Index != i {
					t.Errorf("gpu %d = %+v", i, g)
				}
			}
		})
	}
	if _, err := ParseNvidiaSMI("just-a-name\n"); err == nil {
		t.Error("expected error for malformed line")
	}
	gpus, err := ParseNvidiaSMI("Weird, Inc. GPU, 8192, 0\n")
	if err != nil || gpus[0].Name != "Weird, Inc. GPU" {
		t.Errorf("name with comma: %+v %v", gpus, err)
	}
}

func TestParseRocmSMI(t *testing.T) {
	names := ParseRocmSMIProduct(readTestdata(t, "rocm_smi_productname.json"))
	gpus, err := ParseRocmSMIMem(readTestdata(t, "rocm_smi_meminfo.json"), names)
	if err != nil {
		t.Fatal(err)
	}
	want := []GPU{
		{Vendor: "amd", Name: "Navi 31 [Radeon RX 7900 XTX]", VRAMBytes: 25753026560, UsedBytes: 283242496, Source: "rocm-smi"},
		{Vendor: "amd", Name: "Navi 21 [Radeon RX 6800/6800 XT / 6900 XT]", VRAMBytes: 17163091968, UsedBytes: 10903552, Source: "rocm-smi"},
	}
	if len(gpus) != len(want) {
		t.Fatalf("got %d GPUs", len(gpus))
	}
	for i := range want {
		if gpus[i] != want[i] {
			t.Errorf("gpu %d = %+v, want %+v", i, gpus[i], want[i])
		}
	}
	if _, err := ParseRocmSMIMem("ERROR: no devices", nil); err == nil {
		t.Error("expected error for non-JSON output")
	}
}

func TestSysfsAMDGPUs(t *testing.T) {
	fsys := fstest.MapFS{
		"sys/class/drm/card0/device/vendor":              {Data: []byte("0x1002\n")},
		"sys/class/drm/card0/device/mem_info_vram_total": {Data: []byte("17163091968\n")},
		"sys/class/drm/card0/device/mem_info_vram_used":  {Data: []byte("1048576\n")},
		"sys/class/drm/card0/device/product_name":        {Data: []byte("AMD Radeon RX 6800 XT\n")},
		"sys/class/drm/card1/device/vendor":              {Data: []byte("0x10de\n")},
		"sys/class/drm/card1/device/mem_info_vram_total": {Data: []byte("8589934592\n")},
		"sys/class/drm/card2/device/vendor":              {Data: []byte("0x1002\n")},
		"sys/class/drm/card2/device/mem_info_vram_total": {Data: []byte("536870912\n")},
		"sys/class/drm/card0-DP-1/status":                {Data: []byte("connected\n")},
	}
	gpus, err := SysfsAMDGPUs(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 2 || gpus[0].Name != "AMD Radeon RX 6800 XT" || gpus[0].VRAMBytes != 17163091968 ||
		gpus[1].Name != "AMD GPU (card2)" {
		t.Fatalf("got %+v", gpus)
	}

	// detectAMD drops the 512 MiB APU carve-out with a note.
	var info Info
	kept := detectAMD(notFoundRunner, fsys, &info)
	if len(kept) != 1 || len(info.Notes) != 1 || !strings.Contains(info.Notes[0], "integrated") {
		t.Errorf("kept=%+v notes=%v", kept, info.Notes)
	}
}

func TestParseAppleChip(t *testing.T) {
	tests := map[string]string{
		"Apple M1":       "M1",
		"Apple M2 Pro":   "M2 Pro",
		"Apple M3 Max":   "M3 Max",
		"Apple M1 Ultra": "M1 Ultra",
		"Apple M4":       "M4",
		"Intel(R) Core(TM) i9-9980HK CPU @ 2.40GHz": "",
		"VirtualApple @ 2.50GHz processor":          "",
	}
	for in, want := range tests {
		if got := ParseAppleChip(in); got != want {
			t.Errorf("ParseAppleChip(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultGPUUsable(t *testing.T) {
	tests := []struct{ ram, want uint64 }{
		{8 * GiB, 8 * GiB / 3 * 2},
		{36 * GiB, 24 * GiB},
		{64 * GiB, 48 * GiB},
		{192 * GiB, 144 * GiB},
	}
	for _, tt := range tests {
		if got := DefaultGPUUsable(tt.ram); got != tt.want {
			t.Errorf("DefaultGPUUsable(%d GiB) = %d, want %d", tt.ram/GiB, got, tt.want)
		}
	}
}

// sysctlRunner fakes `sysctl -n key` from a "key: value" testdata file.
func sysctlRunner(t *testing.T, file string) Runner {
	vals := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(readTestdata(t, file)))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ": "); ok {
			vals[k] = v
		}
	}
	return func(name string, args ...string) ([]byte, error) {
		if name != "sysctl" || len(args) != 2 || args[0] != "-n" {
			return nil, fmt.Errorf("%s: %w", name, ErrToolNotFound)
		}
		v, ok := vals[args[1]]
		if !ok {
			return nil, fmt.Errorf("sysctl: unknown oid '%s'", args[1])
		}
		return []byte(v + "\n"), nil
	}
}

func notFoundRunner(name string, args ...string) ([]byte, error) {
	return nil, fmt.Errorf("%s: %w", name, ErrToolNotFound)
}

func TestDetectDarwin(t *testing.T) {
	tests := []struct {
		file         string
		goarch       string
		appleSilicon bool
		chip         string
		perf, eff    int
		physical     int
		ram          uint64
		gpuUsable    uint64
		source       string
	}{
		{"sysctl_m2pro.txt", "arm64", true, "M2 Pro", 8, 4, 12, 32 * GiB, 32 * GiB / 3 * 2, "default: 2/3 of RAM"},
		// amd64 binary under Rosetta is still Apple Silicon (hw.optional.arm64=1).
		{"sysctl_m3max_wired.txt", "amd64", true, "M3 Max", 12, 4, 16, 128 * GiB, 120000 << 20, "iogpu.wired_limit_mb"},
		{"sysctl_intel.txt", "amd64", false, "", 0, 0, 8, 32 * GiB, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			info := detectDarwin(sysctlRunner(t, tt.file), tt.goarch)
			if info.AppleSilicon != tt.appleSilicon || info.Chip != tt.chip ||
				info.PerfCores != tt.perf || info.EfficiencyCore != tt.eff ||
				info.PhysicalCores != tt.physical || info.RAMBytes != tt.ram ||
				info.GPUUsableBytes != tt.gpuUsable || info.GPUUsableSource != tt.source {
				t.Errorf("got %+v", info)
			}
			if tt.appleSilicon {
				if len(info.GPUs) != 1 || !info.GPUs[0].Unified || info.TotalVRAM() != tt.gpuUsable {
					t.Errorf("unified GPU entry wrong: %+v", info.GPUs)
				}
				if info.HasDiscreteGPU() {
					t.Error("Apple Silicon must not count as discrete GPU")
				}
			} else if len(info.GPUs) != 0 {
				t.Errorf("Intel Mac should report no GPUs, got %+v", info.GPUs)
			}
		})
	}
	info := detectDarwin(notFoundRunner, "arm64")
	if len(info.Notes) == 0 {
		t.Error("expected a note when sysctl is missing")
	}
}

func TestDetectLinux(t *testing.T) {
	fsys := fstest.MapFS{
		"proc/meminfo": {Data: []byte(readTestdata(t, "meminfo_vm.txt"))},
		"proc/cpuinfo": {Data: []byte(readTestdata(t, "cpuinfo_smt_x86.txt"))},
	}
	nvidia := readTestdata(t, "nvidia_smi_multi.txt")
	rocm := readTestdata(t, "rocm_smi_meminfo.json")
	run := func(name string, args ...string) ([]byte, error) {
		switch name {
		case "nvidia-smi":
			return []byte(nvidia), nil
		case "rocm-smi":
			if args[0] == "--showmeminfo" {
				return []byte(rocm), nil
			}
			return nil, errors.New("exit status 2")
		}
		return nil, fmt.Errorf("%s: %w", name, ErrToolNotFound)
	}
	info := detectLinux(run, fsys, 4, "amd64")
	if info.CPUModel != "AMD Ryzen 9 7950X 16-Core Processor" || info.PhysicalCores != 2 || info.LogicalCores != 4 {
		t.Errorf("cpu: %+v", info)
	}
	if len(info.GPUs) != 5 {
		t.Fatalf("want 3 NVIDIA + 2 AMD GPUs, got %+v", info.GPUs)
	}
	for i, g := range info.GPUs {
		if g.Index != i {
			t.Errorf("gpu %d has index %d", i, g.Index)
		}
	}
	want := uint64(24576+24576+81920)<<20 + 25753026560 + 17163091968
	if info.TotalVRAM() != want || !info.HasDiscreteGPU() {
		t.Errorf("TotalVRAM = %d, want %d", info.TotalVRAM(), want)
	}

	// No tools, empty /sys: no GPUs, notes, no panic.
	bare := detectLinux(notFoundRunner, fstest.MapFS{}, 2, "arm64")
	if len(bare.GPUs) != 0 || len(bare.Notes) < 3 || bare.HasDiscreteGPU() {
		t.Errorf("bare: %+v", bare)
	}
}

func TestMeasureRAMBandwidth(t *testing.T) {
	if testing.Short() {
		t.Skip("benchmark")
	}
	bw := MeasureRAMBandwidth(0)
	// Any real machine falls between a slow single-channel DIMM and HBM.
	if bw < 1 || bw > 10000 {
		t.Errorf("implausible bandwidth %v GB/s", bw)
	}
	t.Logf("measured %v GB/s", bw)
	if MeasureRAMBandwidth(512<<20) != 0 {
		t.Error("too little free memory must give 0")
	}
}

func TestSum(t *testing.T) {
	for n := 0; n < 20; n++ {
		s := make([]uint64, n)
		var want uint64
		for i := range s {
			s[i] = uint64(i * 3)
			want += s[i]
		}
		if got := sum(s); got != want {
			t.Errorf("sum(len %d) = %d, want %d", n, got, want)
		}
	}
}
