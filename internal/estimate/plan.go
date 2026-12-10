package estimate

import "math"

// Mode says where the model runs.
type Mode string

const (
	ModeGPU     Mode = "GPU"
	ModePartial Mode = "Partial offload"
	ModeCPU     Mode = "CPU-only"
)

// SystemRAMShare is the fraction of available system RAM llmcap is willing to
// spend on a model, leaving headroom for the OS and other programs.
const SystemRAMShare = 0.8

// Machine is the subset of hardware facts budgets are computed from.
type Machine struct {
	AppleSilicon bool
	// GPUBytes is total VRAM, or GPU-usable unified memory on Apple Silicon.
	GPUBytes    uint64
	DiscreteGPU bool
	RAMBytes    uint64
	// AvailableBytes is Linux MemAvailable; 0 means unknown (macOS), and
	// RAMBytes is used instead.
	AvailableBytes uint64
	// GPUBandwidthGBps is the effective GPU bandwidth; 0 means unknown.
	GPUBandwidthGBps float64
	// RAMBandwidthGBps is measured system RAM read bandwidth; 0 means unknown.
	RAMBandwidthGBps float64
}

// Budget is how much memory one run mode may use.
type Budget struct {
	Mode  Mode    `json:"mode"`
	Bytes float64 `json:"bytes"`
	// BandwidthGBps is the GPU's peak bandwidth (GPU and partial offload);
	// 0 = unknown.
	BandwidthGBps float64 `json:"bandwidth_gbps,omitempty"`
	// RAMBandwidthGBps is measured system RAM bandwidth (CPU-only and
	// partial offload); 0 = unknown.
	RAMBandwidthGBps float64 `json:"ram_bandwidth_gbps,omitempty"`
	// GPUBytes is the GPU's share of a partial-offload budget.
	GPUBytes float64 `json:"gpu_bytes,omitempty"`
}

// TokPerSec estimates decode speed for a model of paramsB at quant q whose
// total footprint is totalBytes. It returns 0 when a bandwidth it needs is
// unknown.
//
//   - GPU: peak GPU bandwidth × Efficiency / weights.
//   - CPU-only: measured RAM bandwidth × MeasuredEfficiency / weights.
//   - Partial offload: layers are split in proportion to memory, so the GPU
//     holds GPUBytes/totalBytes of the weights and RAM the rest. Each token
//     reads both parts in turn, so the times add up.
func (b Budget) TokPerSec(q Quant, paramsB, totalBytes float64) float64 {
	w := WeightsBytes(paramsB, q)
	if w <= 0 {
		return 0
	}
	switch b.Mode {
	case ModeGPU:
		return TokensPerSecond(b.BandwidthGBps, w)
	case ModeCPU:
		if b.RAMBandwidthGBps <= 0 {
			return 0
		}
		return b.RAMBandwidthGBps * 1e9 * MeasuredEfficiency / w
	case ModePartial:
		if b.BandwidthGBps <= 0 || b.RAMBandwidthGBps <= 0 || totalBytes <= 0 {
			return 0
		}
		onGPU := math.Min(1, b.GPUBytes/totalBytes)
		secs := onGPU*w/(b.BandwidthGBps*1e9*Efficiency) +
			(1-onGPU)*w/(b.RAMBandwidthGBps*1e9*MeasuredEfficiency)
		return 1 / secs
	}
	return 0
}

// Budgets returns the run modes that apply to m, best first.
//
//   - Apple Silicon: GPU, using the GPU-usable share of unified memory.
//   - Discrete GPU: GPU (all VRAM), then partial offload (VRAM + 80% of
//     available RAM).
//   - Otherwise: CPU-only, 80% of available RAM (or of total RAM when
//     availability is unknown, as on macOS).
func Budgets(m Machine) []Budget {
	sysRAM := m.AvailableBytes
	if sysRAM == 0 {
		sysRAM = m.RAMBytes
	}
	spare := math.Round(SystemRAMShare * float64(sysRAM))

	switch {
	case m.AppleSilicon && m.GPUBytes > 0:
		return []Budget{{Mode: ModeGPU, Bytes: float64(m.GPUBytes), BandwidthGBps: m.GPUBandwidthGBps}}
	case m.DiscreteGPU && m.GPUBytes > 0:
		return []Budget{
			{Mode: ModeGPU, Bytes: float64(m.GPUBytes), BandwidthGBps: m.GPUBandwidthGBps},
			{Mode: ModePartial, Bytes: float64(m.GPUBytes) + spare, GPUBytes: float64(m.GPUBytes),
				BandwidthGBps: m.GPUBandwidthGBps, RAMBandwidthGBps: m.RAMBandwidthGBps},
		}
	default:
		return []Budget{{Mode: ModeCPU, Bytes: spare, RAMBandwidthGBps: m.RAMBandwidthGBps}}
	}
}

// Cell is the result for one context size.
type Cell struct {
	Ctx        int     `json:"ctx"`
	MaxParamsB float64 `json:"max_params_b"`          // 0 = nothing fits
	TotalBytes float64 `json:"total_bytes,omitempty"` // memory used by that model
}

// Row is one quantization under one run mode.
type Row struct {
	Quant       Quant   `json:"quant"`
	Mode        Mode    `json:"mode"`
	BudgetBytes float64 `json:"budget_bytes"`
	Cells       []Cell  `json:"contexts"`
	// TokPerSec is the decode-speed estimate for the model that fits at
	// RefCtx; 0 means unknown or nothing fits.
	TokPerSec     float64 `json:"tok_per_sec,omitempty"`
	RefCtx        int     `json:"tok_per_sec_ctx"`
	BandwidthGBps float64 `json:"bandwidth_gbps,omitempty"`

	budget Budget
}

// Cell returns the cell for ctx, if present.
func (r Row) Cell(ctx int) (Cell, bool) {
	for _, c := range r.Cells {
		if c.Ctx == ctx {
			return c, true
		}
	}
	return Cell{}, false
}

// Plan evaluates every budget × quant × context.
func Plan(budgets []Budget, quants []Quant, ctxs []int, refCtx int) []Row {
	var rows []Row
	for _, b := range budgets {
		for _, q := range quants {
			row := Row{Quant: q, Mode: b.Mode, BudgetBytes: b.Bytes, RefCtx: refCtx, BandwidthGBps: b.BandwidthGBps, budget: b}
			for _, ctx := range ctxs {
				p := MaxParams(b.Bytes, q, ctx)
				c := Cell{Ctx: ctx, MaxParamsB: p}
				if p > 0 {
					c.TotalBytes = math.Round(Estimate(p, q, ctx).Total)
				}
				row.Cells = append(row.Cells, c)
			}
			if c, ok := row.Cell(refCtx); ok && c.MaxParamsB > 0 {
				row.TokPerSec = b.TokPerSec(q, c.MaxParamsB, c.TotalBytes)
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// Recommendation is the one-line "best fit" summary.
type Recommendation struct {
	Found      bool    `json:"found"`
	MaxParamsB float64 `json:"max_params_b,omitempty"`
	Quant      string  `json:"quant,omitempty"`
	Ctx        int     `json:"ctx,omitempty"`
	Mode       Mode    `json:"mode,omitempty"`
	TokPerSec  float64 `json:"tok_per_sec,omitempty"`
}

// quantPreference ranks formats by quality-per-byte: Q4_K_M is the usual
// sweet spot, then progressively higher quality, with Q3_K_M (noticeable
// quality loss) and FP16 (rarely worth the memory) last.
var quantPreference = []string{"Q4_K_M", "Q5_K_M", "Q6_K", "Q8_0", "Q3_K_M", "FP16"}

// Recommend picks the best fit. It tries modes in budget order (fastest
// first), the reference context and then smaller ones, and quantizations in
// quantPreference order. It returns the first combination that fits anything.
func Recommend(rows []Row, ctxs []int, refCtx int) Recommendation {
	order := []int{refCtx}
	for i := len(ctxs) - 1; i >= 0; i-- { // then fall back to smaller contexts
		if ctxs[i] < refCtx {
			order = append(order, ctxs[i])
		}
	}
	var modes []Mode
	seen := map[Mode]bool{}
	for _, r := range rows {
		if !seen[r.Mode] {
			seen[r.Mode] = true
			modes = append(modes, r.Mode)
		}
	}
	for _, mode := range modes {
		for _, ctx := range order {
			for _, qn := range quantPreference {
				for _, r := range rows {
					if r.Mode != mode || r.Quant.Name != qn {
						continue
					}
					c, ok := r.Cell(ctx)
					if !ok || c.MaxParamsB <= 0 {
						continue
					}
					return Recommendation{
						Found: true, MaxParamsB: c.MaxParamsB, Quant: qn, Ctx: ctx, Mode: mode,
						TokPerSec: r.budget.TokPerSec(r.Quant, c.MaxParamsB, c.TotalBytes),
					}
				}
			}
		}
	}
	return Recommendation{}
}
