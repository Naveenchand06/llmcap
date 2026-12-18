// Command gen prints the data for the website's demo. It runs llmcap's own
// estimator and report code on a few example machines, so the page cannot
// drift from the tool. Usage, from the repository root:
//
//	go run ./site/gen > site/src/machines.json
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
	"github.com/Naveenchand06/llmcap/internal/output"
)

// release is the version shown in the example output.
const release = "0.1.1"

type example struct {
	id, label string
	info      hw.Info
}

type cell struct {
	Params   float64 `json:"params"` // billions, 0 = nothing fits
	Weights  float64 `json:"weights,omitempty"`
	KV       float64 `json:"kv,omitempty"`
	Overhead float64 `json:"overhead,omitempty"`
	Tok      float64 `json:"tok,omitempty"`
}

type quantRow struct {
	Quant string `json:"quant"`
	Cells []cell `json:"cells"` // one per context size
}

type mode struct {
	Mode   string     `json:"mode"`
	Budget float64    `json:"budget"`
	Rows   []quantRow `json:"rows"`
}

type machine struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Facts  [][2]string `json:"facts"`
	Modes  []mode      `json:"modes"`
	Report string      `json:"report"`
}

func apple(chip string, ramGB uint64, perf, eff int) hw.Info {
	ram := ramGB * hw.GiB
	usable, source := hw.DefaultGPUUsable(ram), "default: 2/3 of RAM"
	if ramGB > 36 {
		source = "default: 3/4 of RAM"
	}
	return hw.Info{OS: "darwin", Arch: "arm64", CPUModel: "Apple " + chip, Chip: chip, AppleSilicon: true,
		PhysicalCores: perf + eff, LogicalCores: perf + eff, PerfCores: perf, EfficiencyCore: eff,
		RAMBytes: ram, GPUUsableBytes: usable, GPUUsableSource: source,
		GPUs: []hw.GPU{{Vendor: "apple", Name: "Apple " + chip + " GPU", VRAMBytes: usable, Unified: true}}}
}

// linux describes a PC. Free RAM and RAM speed are assumptions: on a real
// machine llmcap reads the first and measures the second.
func linux(cpu string, cores, threads int, ramGB, freeGB uint64, ramBW float64, gpus ...hw.GPU) hw.Info {
	return hw.Info{OS: "linux", Arch: "amd64", CPUModel: cpu, PhysicalCores: cores, LogicalCores: threads,
		RAMBytes: ramGB * hw.GiB, AvailableBytes: freeGB * hw.GiB, RAMBandwidthGBps: ramBW, GPUs: gpus}
}

func nvidia(index int, name string, vramGB uint64) hw.GPU {
	return hw.GPU{Index: index, Vendor: "nvidia", Name: "NVIDIA GeForce " + name, VRAMBytes: vramGB * hw.GiB}
}

var examples = []example{
	{"air", "MacBook Air, M2", apple("M2", 16, 4, 4)},
	{"mbp", "MacBook Pro, M4 Pro", apple("M4 Pro", 48, 10, 4)},
	{"laptop", "Laptop without a GPU", linux("Intel Core Ultra 7 155H", 16, 22, 32, 24, 60)},
	{"gaming", "PC with an RTX 4070", linux("AMD Ryzen 7 7800X3D", 8, 16, 32, 24, 55, nvidia(0, "RTX 4070", 12))},
	{"dual", "Two RTX 3090s", linux("AMD Ryzen 9 7950X", 16, 32, 64, 50, 60, nvidia(0, "RTX 3090", 24), nvidia(1, "RTX 3090", 24))},
}

func gb(b float64) float64 { return math.Round(b/hw.GiB*100) / 100 }

func facts(i hw.Info, bw float64) [][2]string {
	f := [][2]string{{"CPU", i.CPUModel}}
	if i.AppleSilicon {
		return append(f,
			[2]string{"Memory", output.GB(float64(i.RAMBytes)) + " unified"},
			[2]string{"GPU may use", output.GB(float64(i.GPUUsableBytes))},
			[2]string{"Bandwidth", fmt.Sprintf("%.0f GB/s", bw)})
	}
	f = append(f, [2]string{"RAM", output.GB(float64(i.RAMBytes))},
		[2]string{"Free RAM", output.GB(float64(i.AvailableBytes))},
		[2]string{"RAM speed", fmt.Sprintf("%.0f GB/s", i.RAMBandwidthGBps)})
	if len(i.GPUs) == 0 {
		return append(f, [2]string{"GPU", "none"})
	}
	name := strings.TrimPrefix(i.GPUs[0].Name, "NVIDIA GeForce ")
	if n := len(i.GPUs); n > 1 {
		name = fmt.Sprintf("%d × %s", n, name)
	}
	return append(f, [2]string{"GPU", name}, [2]string{"VRAM", output.GB(float64(i.TotalVRAM()))},
		[2]string{"GPU speed", fmt.Sprintf("%.0f GB/s", bw)})
}

func main() {
	ctxs, ref := []int{4 << 10, 32 << 10, 128 << 10}, 32<<10
	var out []machine
	for _, ex := range examples {
		i := ex.info
		per := make([]float64, len(i.GPUs))
		for n, g := range i.GPUs {
			if i.AppleSilicon {
				per[n] = estimate.AppleBandwidth(i.Chip)
			} else {
				per[n] = estimate.GPUBandwidth(g.Name)
			}
		}
		bw := estimate.MultiGPUBandwidth(per)
		budgets := estimate.Budgets(estimate.Machine{AppleSilicon: i.AppleSilicon, GPUBytes: i.TotalVRAM(),
			DiscreteGPU: i.HasDiscreteGPU(), RAMBytes: i.RAMBytes, AvailableBytes: i.AvailableBytes,
			GPUBandwidthGBps: bw, RAMBandwidthGBps: i.RAMBandwidthGBps})
		rows := estimate.Plan(budgets, estimate.Quants, ctxs, ref)

		m := machine{ID: ex.id, Label: ex.label, Facts: facts(i, bw)}
		for _, b := range budgets {
			md := mode{Mode: string(b.Mode), Budget: gb(b.Bytes)}
			for _, q := range estimate.Quants {
				r := quantRow{Quant: q.Name}
				for _, ctx := range ctxs {
					p := estimate.MaxParams(b.Bytes, q, ctx)
					if p == 0 {
						r.Cells = append(r.Cells, cell{})
						continue
					}
					e := estimate.Estimate(p, q, ctx)
					r.Cells = append(r.Cells, cell{Params: p, Weights: gb(e.Weights), KV: gb(e.KVCache),
						Overhead: gb(e.Overhead), Tok: math.Round(b.TokPerSec(q, p, e.Total)*100) / 100})
				}
				md.Rows = append(md.Rows, r)
			}
			m.Modes = append(m.Modes, md)
		}
		var text strings.Builder
		if err := output.RenderText(&text, output.Report{Version: release, Hardware: i, GPUBandwidth: per, Budgets: budgets,
			Ctxs: ctxs, RefCtx: ref, Rows: rows, Recommendation: estimate.Recommend(rows, ctxs, ref)}, false); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		m.Report = strings.TrimRight(text.String(), "\n")
		out = append(out, m)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
