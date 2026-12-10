// Package output renders an llmcap report as an aligned text table or JSON.
package output

import (
	"fmt"
	"math"
	"strconv"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
)

// Report is everything one run of llmcap produces.
type Report struct {
	Version  string
	Hardware hw.Info
	// GPUBandwidth is peak bandwidth in GB/s per entry of Hardware.GPUs
	// (0 = unknown).
	GPUBandwidth   []float64
	Budgets        []estimate.Budget
	Ctxs           []int
	RefCtx         int
	Rows           []estimate.Row
	Recommendation estimate.Recommendation
	// Notes are run-level notes (e.g. overrides) shown after hardware notes.
	Notes []string
}

// AllNotes returns hardware notes followed by run notes.
func (r Report) AllNotes() []string {
	return append(append([]string{}, r.Hardware.Notes...), r.Notes...)
}

// CtxLabel renders a context length: 4096 → "4K", 1048576 → "1M", 5000 → "5000".
func CtxLabel(ctx int) string {
	switch {
	case ctx >= 1<<20 && ctx%(1<<20) == 0:
		return strconv.Itoa(ctx>>20) + "M"
	case ctx >= 1<<10 && ctx%(1<<10) == 0:
		return strconv.Itoa(ctx>>10) + "K"
	}
	return strconv.Itoa(ctx)
}

// ParamsLabel renders a parameter count: 32 → "32B", 7.5 → "7.5B", 0 → "-".
func ParamsLabel(p float64) string {
	if p <= 0 {
		return "-"
	}
	if p == math.Trunc(p) {
		return fmt.Sprintf("%.0fB", p)
	}
	return fmt.Sprintf("%.1fB", p)
}

// TokLabel renders a speed estimate: "~25", "~2.4", "<0.1" or "n/a".
func TokLabel(tps float64) string {
	switch {
	case tps <= 0:
		return "n/a"
	case tps < 0.1:
		return "<0.1"
	case tps < 10:
		return fmt.Sprintf("~%.1f", tps)
	}
	return fmt.Sprintf("~%.0f", tps)
}

// GB renders bytes as GiB with one decimal ("GB" is GiB throughout llmcap).
func GB(b float64) string {
	return fmt.Sprintf("%.1f GB", b/hw.GiB)
}

// budgetBasis explains where a budget number comes from.
func budgetBasis(mode estimate.Mode, info hw.Info) string {
	ramWord := "available RAM"
	if info.AvailableBytes == 0 {
		ramWord = "RAM"
	}
	switch mode {
	case estimate.ModeGPU:
		if info.AppleSilicon {
			return "GPU-usable unified memory"
		}
		return "total VRAM"
	case estimate.ModePartial:
		return "VRAM + 80% of " + ramWord
	default:
		return "80% of " + ramWord
	}
}
