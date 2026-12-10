package estimate

import (
	"math"
	"testing"
)

func q(name string) Quant {
	qs, err := ParseQuants(name)
	if err != nil {
		panic(err)
	}
	return qs[0]
}

func approx(a, b float64) bool { return math.Abs(a-b) <= 1e-6*math.Max(1, math.Abs(b)) }

func TestShapeFor(t *testing.T) {
	tests := []struct {
		paramsB                  float64
		layers, kvHeads, headDim float64
	}{
		{8.0, 32, 8, 128},   // exact row
		{70.6, 80, 8, 128},  // exact row
		{5.6, 30, 8, 128},   // midway 3.2B..8B
		{2.2, 22, 8, 96},    // midway 1.2B..3.2B: head_dim interpolates too
		{0.6, 8, 8, 64},     // below table: layers scale down
		{1000, 126, 8, 128}, // above table: clamp to last row
		{23.8, 56, 8, 128},  // midway 14.8B..32.8B
	}
	for _, tt := range tests {
		s := ShapeFor(tt.paramsB)
		if !approx(s.Layers, tt.layers) || !approx(s.KVHeads, tt.kvHeads) || !approx(s.HeadDim, tt.headDim) {
			t.Errorf("ShapeFor(%v) = %+v, want L=%v H=%v D=%v", tt.paramsB, s, tt.layers, tt.kvHeads, tt.headDim)
		}
	}
}

func TestShapeMonotonic(t *testing.T) {
	prev := 0.0
	for p := StepB; p <= 600; p += StepB {
		kv := ShapeFor(p).KVBytesPerToken()
		if kv < prev {
			t.Fatalf("KV bytes/token decreased at %vB: %v < %v", p, kv, prev)
		}
		prev = kv
	}
}

func TestEstimate(t *testing.T) {
	tests := []struct {
		name                  string
		paramsB               float64
		quant                 string
		ctx                   int
		weights, kv, overhead float64
	}{
		// 8B Q4_K_M @4K: 4.85 GB weights; KV = 2·32·8·128·2·4096 = 0.5 GiB.
		{"8B Q4 4K", 8, "Q4_K_M", 4096, 4.85e9, 0.5 * GiB, 0.485e9 + 0.5*GiB},
		// 70.6B (Llama 70B row) FP16 @128K: KV = 327680 B/token × 131072 = 40 GiB.
		{"70B FP16 128K", 70.6, "FP16", 131072, 141.2e9, 40 * GiB, 14.12e9 + 0.5*GiB},
		// 32.8B Q8_0 @32K: KV = 2·64·8·128·2·32768 = 8 GiB.
		{"32B Q8 32K", 32.8, "Q8_0", 32768, 32.8e9 * 8.5 / 8, 8 * GiB, 0.1*32.8e9*8.5/8 + 0.5*GiB},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := Estimate(tt.paramsB, q(tt.quant), tt.ctx)
			if !approx(b.Weights, tt.weights) || !approx(b.KVCache, tt.kv) || !approx(b.Overhead, tt.overhead) {
				t.Errorf("got %+v", b)
			}
			if !approx(b.Total, tt.weights+tt.kv+tt.overhead) {
				t.Errorf("total %v != sum", b.Total)
			}
		})
	}
}

// bruteMaxParams is the obviously-correct linear scan MaxParams must match.
func bruteMaxParams(budget float64, qt Quant, ctx int) float64 {
	best := 0.0
	for _, p := range []float64{0.1, 0.2, 0.3, 0.4} {
		if Estimate(p, qt, ctx).Total <= budget {
			best = p
		}
	}
	for p := StepB; p <= 2000; p += StepB {
		if Estimate(p, qt, ctx).Total <= budget {
			best = p
		} else {
			break
		}
	}
	return best
}

func TestMaxParams(t *testing.T) {
	budgets := []float64{0, 0.5 * GiB, 1 * GiB, 1.5 * GiB, 4 * GiB, 8 * GiB, 12 * GiB, 16 * GiB,
		21.3 * GiB, 24 * GiB, 48 * GiB, 80 * GiB, 96 * GiB, 192 * GiB, 384 * GiB, 512 * GiB}
	ctxs := []int{4096, 32768, 65536, 131072}
	for _, qt := range Quants {
		for _, b := range budgets {
			for _, ctx := range ctxs {
				got, want := MaxParams(b, qt, ctx), bruteMaxParams(b, qt, ctx)
				if got != want {
					t.Errorf("MaxParams(%.1f GiB, %s, %d) = %v, want %v", b/GiB, qt.Name, ctx, got, want)
				}
			}
		}
	}
}

// Spot checks against hand-derived expectations, so a formula change that
// keeps MaxParams and the oracle consistent is still caught.
func TestMaxParamsGolden(t *testing.T) {
	tests := []struct {
		budget float64
		quant  string
		ctx    int
		want   float64
	}{
		{24 * GiB, "Q4_K_M", 4096, 36},  // RTX 4090: 21.8 weights + 2.7 overhead + 1.1 KV = 25.6e9 of 25.8e9
		{24 * GiB, "Q4_K_M", 32768, 26}, // 15.8 weights + 2.1 overhead + 7.8 KV = 25.65e9
		{24 * GiB, "Q8_0", 4096, 20.5},
		{24 * GiB, "FP16", 4096, 11},
		{1 * GiB, "Q4_K_M", 131072, 0.1}, // sub-0.5B: 0.06 weights + 0.54 overhead + 0.36 KV
		{0.6 * GiB, "Q4_K_M", 4096, 0.1},
		{0.5 * GiB, "Q4_K_M", 4096, 0},   // nothing fits: fixed overhead alone is 0.5 GiB
		{48 * GiB, "Q4_K_M", 131072, 28}, // KV (32e9) dominates at 128K
	}
	for _, tt := range tests {
		if got := MaxParams(tt.budget, q(tt.quant), tt.ctx); got != tt.want {
			t.Errorf("MaxParams(%v GiB, %s, %d) = %v, want %v", tt.budget/GiB, tt.quant, tt.ctx, got, tt.want)
		}
	}
}

func TestTokensPerSecond(t *testing.T) {
	// 1008 GB/s, 20 GB of weights: 1008/20·0.6 = 30.24.
	if got := TokensPerSecond(1008, 20e9); !approx(got, 30.24) {
		t.Errorf("got %v", got)
	}
	if TokensPerSecond(0, 20e9) != 0 || TokensPerSecond(100, 0) != 0 {
		t.Error("unknown bandwidth or empty model must give 0")
	}
}

func TestParseQuants(t *testing.T) {
	qs, err := ParseQuants("q4_k_m, Q8_0")
	if err != nil || len(qs) != 2 || qs[0].Name != "Q4_K_M" || qs[1].BitsPerWeight != 8.5 {
		t.Errorf("got %+v %v", qs, err)
	}
	for _, bad := range []string{"Q2_K", "", ","} {
		if _, err := ParseQuants(bad); err == nil {
			t.Errorf("ParseQuants(%q) should fail", bad)
		}
	}
}

func TestBandwidth(t *testing.T) {
	gpus := map[string]float64{
		"NVIDIA GeForce RTX 4090":            1008,
		"NVIDIA GeForce RTX 4090 Laptop GPU": 576,
		"NVIDIA GeForce RTX 3090 Ti":         1008,
		"NVIDIA GeForce RTX 3090":            936,
		"NVIDIA A100-SXM4-80GB":              2039,
		"NVIDIA A100-PCIE-40GB":              1555,
		"NVIDIA H100 80GB HBM3":              3350,
		"NVIDIA L4":                          300,
		"NVIDIA L40S":                        864,
		"Tesla T4":                           320,
		"NVIDIA RTX 6000 Ada Generation":     960,
		"Navi 31 [Radeon RX 7900 XTX]":       960,
		"AMD Instinct MI300X":                5300,
		"NVIDIA GB10":                        0,
		"Some Future GPU 9000":               0,
		"NVIDIA GeForce GTX 1080":            0,
	}
	for name, want := range gpus {
		if got := GPUBandwidth(name); got != want {
			t.Errorf("GPUBandwidth(%q) = %v, want %v", name, got, want)
		}
	}
	if AppleBandwidth("M2 Pro") != 200 || AppleBandwidth("M9") != 0 {
		t.Error("AppleBandwidth lookup wrong")
	}
	tests := []struct {
		in   []float64
		want float64
	}{
		{nil, 0}, {[]float64{936, 936}, 936}, {[]float64{1008, 936}, 936}, {[]float64{1008, 0}, 0},
	}
	for _, tt := range tests {
		if got := MultiGPUBandwidth(tt.in); got != tt.want {
			t.Errorf("MultiGPUBandwidth(%v) = %v", tt.in, got)
		}
	}
}

func TestBudgets(t *testing.T) {
	tests := []struct {
		name string
		m    Machine
		want []Budget
	}{
		{"apple silicon", Machine{AppleSilicon: true, GPUBytes: 21 * GiB, RAMBytes: 32 * GiB, GPUBandwidthGBps: 200},
			[]Budget{{Mode: ModeGPU, Bytes: 21 * GiB, BandwidthGBps: 200}}},
		{"linux dGPU", Machine{GPUBytes: 24 * GiB, DiscreteGPU: true, RAMBytes: 64 * GiB, AvailableBytes: 50 * GiB, GPUBandwidthGBps: 1008},
			[]Budget{{Mode: ModeGPU, Bytes: 24 * GiB, BandwidthGBps: 1008}, {Mode: ModePartial, Bytes: 24*GiB + 40*GiB, BandwidthGBps: 1008}}},
		{"linux cpu", Machine{RAMBytes: 4 * GiB, AvailableBytes: 2 * GiB},
			[]Budget{{Mode: ModeCPU, Bytes: 0.8 * 2 * GiB}}},
		{"intel mac", Machine{RAMBytes: 32 * GiB},
			[]Budget{{Mode: ModeCPU, Bytes: 0.8 * 32 * GiB}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Budgets(tt.m)
			if len(got) != len(tt.want) {
				t.Fatalf("got %+v", got)
			}
			for i := range got {
				if got[i].Mode != tt.want[i].Mode || !approx(got[i].Bytes, tt.want[i].Bytes) || got[i].BandwidthGBps != tt.want[i].BandwidthGBps {
					t.Errorf("budget %d = %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestPlanAndRecommend(t *testing.T) {
	ctxs := []int{4096, 32768, 131072}
	budgets := []Budget{{Mode: ModeGPU, Bytes: 24 * GiB, BandwidthGBps: 1008}, {Mode: ModePartial, Bytes: 64 * GiB, GPUBytes: 24 * GiB, BandwidthGBps: 1008}}
	qs, _ := ParseQuants("Q8_0,Q4_K_M")
	rows := Plan(budgets, qs, ctxs, 32768)
	if len(rows) != 4 || rows[0].Mode != ModeGPU || rows[0].Quant.Name != "Q8_0" || rows[3].Mode != ModePartial {
		t.Fatalf("row layout wrong: %+v", rows)
	}
	gpuQ4 := rows[1]
	c, _ := gpuQ4.Cell(32768)
	if c.MaxParamsB != 26 || c.TotalBytes > 24*GiB {
		t.Errorf("GPU Q4 32K cell = %+v", c)
	}
	wantTPS := 1008e9 / WeightsBytes(26, q("Q4_K_M")) * Efficiency
	if !approx(gpuQ4.TokPerSec, wantTPS) {
		t.Errorf("tok/s = %v, want %v", gpuQ4.TokPerSec, wantTPS)
	}
	if rows[3].TokPerSec != 0 {
		t.Error("partial offload speed must be unknown without RAM bandwidth")
	}
	rec := Recommend(rows, ctxs, 32768)
	if !rec.Found || rec.Quant != "Q4_K_M" || rec.Mode != ModeGPU || rec.MaxParamsB != 26 || rec.Ctx != 32768 {
		t.Errorf("rec = %+v", rec)
	}

	// Tiny CPU budget: nothing fits at 32K, so fall back to 4K.
	rows = Plan([]Budget{{Mode: ModeCPU, Bytes: 0.6 * GiB}}, Quants, ctxs, 32768)
	rec = Recommend(rows, ctxs, 32768)
	if !rec.Found || rec.Ctx != 4096 || rec.Mode != ModeCPU || rec.MaxParamsB != 0.1 || rec.TokPerSec != 0 {
		t.Errorf("fallback rec = %+v", rec)
	}
	// Nothing fits anywhere.
	rows = Plan([]Budget{{Mode: ModeCPU, Bytes: 0.1 * GiB}}, Quants, ctxs, 32768)
	if Recommend(rows, ctxs, 32768).Found {
		t.Error("expected no recommendation")
	}
}

func TestBudgetTokPerSec(t *testing.T) {
	q4 := q("Q4_K_M")
	w := WeightsBytes(8, q4)

	// CPU-only uses measured RAM bandwidth at MeasuredEfficiency.
	cpu := Budget{Mode: ModeCPU, Bytes: 16 * GiB, RAMBandwidthGBps: 50}
	if got, want := cpu.TokPerSec(q4, 8, 6*GiB), 50e9*MeasuredEfficiency/w; !approx(got, want) {
		t.Errorf("cpu = %v, want %v", got, want)
	}
	if (Budget{Mode: ModeCPU, Bytes: 16 * GiB}).TokPerSec(q4, 8, 6*GiB) != 0 {
		t.Error("cpu speed without bandwidth must be unknown")
	}

	// Partial offload: a model twice the size of VRAM is half on the GPU,
	// so per-token time is the sum of the two halves.
	p := Budget{Mode: ModePartial, Bytes: 64 * GiB, GPUBytes: 24 * GiB, BandwidthGBps: 1000, RAMBandwidthGBps: 50}
	big := 70.0
	wb := WeightsBytes(big, q4)
	want := 1 / (0.5*wb/(1000e9*Efficiency) + 0.5*wb/(50e9*MeasuredEfficiency))
	if got := p.TokPerSec(q4, big, 48*GiB); !approx(got, want) {
		t.Errorf("partial = %v, want %v", got, want)
	}
	// It sits between all-RAM and all-GPU speed.
	allGPU := Budget{Mode: ModeGPU, BandwidthGBps: 1000}.TokPerSec(q4, big, 0)
	allCPU := Budget{Mode: ModeCPU, RAMBandwidthGBps: 50}.TokPerSec(q4, big, 0)
	if got := p.TokPerSec(q4, big, 48*GiB); got <= allCPU || got >= allGPU {
		t.Errorf("partial %v not between %v and %v", got, allCPU, allGPU)
	}

	// Plan threads the budget through to the rows and the recommendation.
	rows := Plan([]Budget{cpu}, []Quant{q4}, []int{32768}, 32768)
	rec := Recommend(rows, []int{32768}, 32768)
	if rows[0].TokPerSec <= 0 || !approx(rec.TokPerSec, rows[0].TokPerSec) {
		t.Errorf("row %v, rec %v", rows[0].TokPerSec, rec.TokPerSec)
	}
}
