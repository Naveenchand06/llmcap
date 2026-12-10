package output

import (
	"encoding/json"
	"io"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
)

type jsonGPU struct {
	hw.GPU
	BandwidthGBps float64 `json:"bandwidth_gbps,omitempty"`
}

type jsonHardware struct {
	hw.Info
	GPUs           []jsonGPU `json:"gpus"`
	TotalVRAMBytes uint64    `json:"total_vram_bytes"`
}

type jsonReport struct {
	Version        string                  `json:"version"`
	Hardware       jsonHardware            `json:"hardware"`
	Budgets        []estimate.Budget       `json:"budgets"`
	ContextSizes   []int                   `json:"context_sizes"`
	Results        []estimate.Row          `json:"results"`
	Recommendation estimate.Recommendation `json:"recommendation"`
	Summary        string                  `json:"summary"`
	Notes          []string                `json:"notes"`
	Assumptions    map[string]any          `json:"assumptions"`
}

// RenderJSON writes the report as indented JSON. Byte counts are exact;
// parameter counts are in billions.
func RenderJSON(w io.Writer, r Report) error {
	hwj := jsonHardware{Info: r.Hardware, GPUs: []jsonGPU{}, TotalVRAMBytes: r.Hardware.TotalVRAM()}
	hwj.Info.Notes = nil // reported once, in the top-level notes
	for i, g := range r.Hardware.GPUs {
		jg := jsonGPU{GPU: g}
		if i < len(r.GPUBandwidth) {
			jg.BandwidthGBps = r.GPUBandwidth[i]
		}
		hwj.GPUs = append(hwj.GPUs, jg)
	}
	notes := r.AllNotes()
	if notes == nil {
		notes = []string{}
	}
	out := jsonReport{
		Version:        r.Version,
		Hardware:       hwj,
		Budgets:        r.Budgets,
		ContextSizes:   r.Ctxs,
		Results:        r.Rows,
		Recommendation: r.Recommendation,
		Summary:        RecommendationLine(r.Recommendation),
		Notes:          notes,
		Assumptions: map[string]any{
			"kv_cache_dtype":      "fp16",
			"overhead":            "10% of weights + 0.5 GiB",
			"efficiency":          estimate.Efficiency,
			"step_b":              estimate.StepB,
			"min_params_b":        estimate.MinParamsB,
			"measured_efficiency": estimate.MeasuredEfficiency,
			"system_ram_share":    estimate.SystemRAMShare,
			"attention":           "GQA shapes interpolated from typical dense models",
			"bandwidth_unit":      "GB/s (10^9 bytes)",
			"memory_unit":         "bytes",
		},
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
