// Package estimate turns a memory budget into "largest model that fits".
//
//	total = weights + kv_cache + overhead
//	weights  = params × bits_per_weight / 8
//	kv_cache = 2 × layers × kv_heads × head_dim × context × 2 bytes (FP16)
//	overhead = 10% of weights + 0.5 GiB (runtime, activations, buffers)
package estimate

import (
	"fmt"
	"math"
	"strings"
)

// GiB is 2^30 bytes.
const GiB = 1 << 30

const (
	// StepB is the search granularity in billions of parameters.
	StepB = 0.5
	// SmallStepB is the granularity below StepB, so tiny budgets can still
	// fit 0.1B–0.4B models.
	SmallStepB = 0.1
	// MinParamsB is the smallest model llmcap reports.
	MinParamsB = SmallStepB
	// OverheadFraction of weights added for runtime buffers and activations.
	OverheadFraction = 0.10
	// OverheadFixed bytes added for the runtime (CUDA/Metal context etc.).
	OverheadFixed = 0.5 * GiB
	// Efficiency is the share of peak memory bandwidth a decoder achieves in practice.
	Efficiency = 0.6
	// MeasuredEfficiency is the share of *measured* RAM read bandwidth a CPU
	// decoder achieves. It is higher than Efficiency because the measurement is
	// already a sustained figure, not a spec-sheet peak.
	MeasuredEfficiency = 0.8
)

// Quant is a weight quantization format.
type Quant struct {
	Name          string  `json:"name"`
	BitsPerWeight float64 `json:"bits_per_weight"`
}

// Quants lists the supported formats from largest to smallest. Bits per
// weight are llama.cpp's effective averages for GGUF K-quants, including
// the per-block scales.
var Quants = []Quant{
	{"FP16", 16},
	{"Q8_0", 8.5},
	{"Q6_K", 6.56},
	{"Q5_K_M", 5.69},
	{"Q4_K_M", 4.85},
	{"Q3_K_M", 3.91},
}

// ParseQuants resolves a comma-separated list such as "q4_k_m,Q8_0".
func ParseQuants(list string) ([]Quant, error) {
	var out []Quant
	for _, name := range strings.Split(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		found := false
		for _, q := range Quants {
			if strings.EqualFold(q.Name, name) {
				out = append(out, q)
				found = true
				break
			}
		}
		if !found {
			var names []string
			for _, q := range Quants {
				names = append(names, q.Name)
			}
			return nil, fmt.Errorf("unknown quantization %q (known: %s)", name, strings.Join(names, ", "))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no quantizations given")
	}
	return out, nil
}

// Breakdown is the memory needed for one model configuration, in bytes.
type Breakdown struct {
	ParamsB  float64 `json:"params_b"`
	Weights  float64 `json:"weights_bytes"`
	KVCache  float64 `json:"kv_cache_bytes"`
	Overhead float64 `json:"overhead_bytes"`
	Total    float64 `json:"total_bytes"`
}

// WeightsBytes is params × bits_per_weight / 8.
func WeightsBytes(paramsB float64, q Quant) float64 {
	return paramsB * 1e9 * q.BitsPerWeight / 8
}

// KVCacheBytes is the FP16 KV cache for ctx tokens of context.
func KVCacheBytes(paramsB float64, ctx int) float64 {
	return ShapeFor(paramsB).KVBytesPerToken() * float64(ctx)
}

// Estimate returns the memory breakdown for a model.
func Estimate(paramsB float64, q Quant, ctx int) Breakdown {
	w := WeightsBytes(paramsB, q)
	kv := KVCacheBytes(paramsB, ctx)
	oh := OverheadFraction*w + OverheadFixed
	return Breakdown{ParamsB: paramsB, Weights: w, KVCache: kv, Overhead: oh, Total: w + kv + oh}
}

// MaxParams returns the largest parameter count (in billions) whose Estimate
// fits in budget bytes, or 0 if none does. Results are multiples of StepB,
// or of SmallStepB below StepB.
func MaxParams(budget float64, q Quant, ctx int) float64 {
	if budget <= 0 {
		return 0
	}
	fits := func(n int) bool { return Estimate(float64(n)*StepB, q, ctx).Total <= budget }
	if !fits(1) {
		for k := int(math.Round(StepB/SmallStepB)) - 1; k >= 1; k-- {
			p := math.Round(float64(k)*SmallStepB*10) / 10
			if Estimate(p, q, ctx).Total <= budget {
				return p
			}
		}
		return 0
	}
	// Weights alone bound the answer from above.
	hi := int(math.Floor(budget*8/(q.BitsPerWeight*1e9)/StepB)) + 1
	lo := 1 // invariant: fits(lo) && (hi out of range || !fits(hi))
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if fits(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return float64(lo) * StepB
}

// TokensPerSecond estimates decode speed: each generated token streams all
// weights through memory once, so speed ≈ bandwidth / model size × efficiency.
// Returns 0 when bandwidth is unknown.
func TokensPerSecond(bandwidthGBps, weightsBytes float64) float64 {
	if bandwidthGBps <= 0 || weightsBytes <= 0 {
		return 0
	}
	return bandwidthGBps * 1e9 / weightsBytes * Efficiency
}
