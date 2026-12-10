package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
)

func TestLabels(t *testing.T) {
	ctx := map[int]string{4096: "4K", 32768: "32K", 131072: "128K", 65536: "64K", 1 << 20: "1M", 5000: "5000"}
	for in, want := range ctx {
		if got := CtxLabel(in); got != want {
			t.Errorf("CtxLabel(%d) = %q, want %q", in, got, want)
		}
	}
	params := map[float64]string{0: "-", 0.5: "0.5B", 7.5: "7.5B", 32: "32B", 405: "405B"}
	for in, want := range params {
		if got := ParamsLabel(in); got != want {
			t.Errorf("ParamsLabel(%v) = %q, want %q", in, got, want)
		}
	}
	tok := map[float64]string{0: "n/a", 0.05: "<0.1", 2.44: "~2.4", 25.4: "~25", 131: "~131"}
	for in, want := range tok {
		if got := TokLabel(in); got != want {
			t.Errorf("TokLabel(%v) = %q, want %q", in, got, want)
		}
	}
}

func linuxReport() Report {
	info := hw.Info{
		OS: "linux", Arch: "amd64", CPUModel: "AMD Ryzen 9 7950X", PhysicalCores: 16, LogicalCores: 32,
		RAMBytes: 64 * hw.GiB, AvailableBytes: 50 * hw.GiB,
		GPUs: []hw.GPU{
			{Index: 0, Vendor: "nvidia", Name: "NVIDIA GeForce RTX 3090", VRAMBytes: 24 * hw.GiB, UsedBytes: hw.GiB},
			{Index: 1, Vendor: "nvidia", Name: "NVIDIA GeForce RTX 3090", VRAMBytes: 24 * hw.GiB},
		},
		Notes: []string{"rocm-smi not found"},
	}
	ctxs := []int{4096, 32768, 131072}
	budgets := estimate.Budgets(estimate.Machine{GPUBytes: info.TotalVRAM(), DiscreteGPU: true,
		RAMBytes: info.RAMBytes, AvailableBytes: info.AvailableBytes, GPUBandwidthGBps: 936})
	rows := estimate.Plan(budgets, estimate.Quants, ctxs, 32768)
	return Report{Version: "test", Hardware: info, GPUBandwidth: []float64{936, 936}, Budgets: budgets,
		Ctxs: ctxs, RefCtx: 32768, Rows: rows, Recommendation: estimate.Recommend(rows, ctxs, 32768)}
}

func TestRenderTextAligned(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderText(&buf, linuxReport(), false); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "\033[") {
		t.Error("ANSI codes with colour disabled")
	}
	for _, want := range []string{
		"QUANT  | 4K CTX | 32K CTX | 128K CTX | MODE ",
		"GPUs  2", "[1]   NVIDIA GeForce RTX 3090, 24.0 GB VRAM, ~936 GB/s",
		"(1.0 GB in use)", "VRAM  48.0 GB total", "Partial offload", "rocm-smi not found",
	} {
		if !strings.Contains(squash(out), squash(want)) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Every table line has its "|" separators in the same columns.
	var pipes []int
	tableLines := 0
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, " | ") {
			continue
		}
		tableLines++
		var pos []int
		for i, r := range line {
			if r == '|' {
				pos = append(pos, i)
			}
		}
		if pipes == nil {
			pipes = pos
		} else if len(pos) != len(pipes) || pos[0] != pipes[0] || pos[len(pos)-1] != pipes[len(pipes)-1] {
			t.Errorf("misaligned line %q (pipes %v, want %v)", line, pos, pipes)
		}
	}
	if tableLines != 1+2*len(estimate.Quants) {
		t.Errorf("table has %d lines", tableLines)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "Best fit: ~") || !strings.Contains(last, "Q4_K_M (32K ctx, GPU, ~") {
		t.Errorf("last line = %q", last)
	}
}

func TestRenderTextColour(t *testing.T) {
	var buf bytes.Buffer
	RenderText(&buf, linuxReport(), true)
	if !strings.Contains(buf.String(), ansiGreen+"Q4_K_M") {
		t.Error("expected GPU rows in green")
	}
}

func TestRenderJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(&buf, linuxReport()); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hardware struct {
			GPUs []struct {
				Name          string  `json:"name"`
				BandwidthGBps float64 `json:"bandwidth_gbps"`
			} `json:"gpus"`
			TotalVRAM uint64   `json:"total_vram_bytes"`
			Notes     []string `json:"notes"`
		} `json:"hardware"`
		Results []struct {
			Mode     string `json:"mode"`
			Contexts []struct {
				Ctx        int     `json:"ctx"`
				MaxParamsB float64 `json:"max_params_b"`
			} `json:"contexts"`
		} `json:"results"`
		Recommendation struct {
			Found bool   `json:"found"`
			Quant string `json:"quant"`
		} `json:"recommendation"`
		Summary string   `json:"summary"`
		Notes   []string `json:"notes"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, buf.String())
	}
	if len(got.Hardware.GPUs) != 2 || got.Hardware.GPUs[0].BandwidthGBps != 936 || got.Hardware.TotalVRAM != 48*hw.GiB {
		t.Errorf("hardware = %+v", got.Hardware)
	}
	if got.Hardware.Notes != nil || len(got.Notes) != 1 {
		t.Errorf("notes should appear once at top level: %v / %v", got.Hardware.Notes, got.Notes)
	}
	if len(got.Results) != 12 || len(got.Results[0].Contexts) != 3 || !got.Recommendation.Found ||
		!strings.HasPrefix(got.Summary, "Best fit:") {
		t.Errorf("results = %+v", got)
	}
}

func TestRecommendationLineNothingFits(t *testing.T) {
	if got := RecommendationLine(estimate.Recommendation{}); !strings.Contains(got, "nothing fits") {
		t.Errorf("got %q", got)
	}
}

// squash collapses runs of spaces so checks don't depend on column widths.
func squash(s string) string {
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return s
}
