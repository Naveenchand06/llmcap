package estimate

// Shape is the part of a transformer's architecture that sets KV-cache size.
// Fields are float64 because ShapeFor interpolates between rows.
type Shape struct {
	ParamsB float64 // parameter count, billions
	Layers  float64 // transformer blocks
	KVHeads float64 // key/value heads (grouped-query attention)
	HeadDim float64 // dimension per attention head
}

// shapeTable holds typical dense GQA decoder shapes. llmcap is
// model-agnostic, so it doesn't look up a real model. It assumes a model of N
// billion parameters looks like these published architectures. Rows must stay
// sorted by ParamsB.
//
// Modern open models almost all use 8 KV heads with 128-dim heads. Older
// multi-head-attention models (e.g. Llama 2 7B with 32 KV heads) need ~4×
// more KV cache than estimated here, while MLA or sliding-window models need
// less.
var shapeTable = []Shape{
	// ~1B: Llama 3.2 1B (16 layers, 8 KV heads, head_dim 64).
	{ParamsB: 1.2, Layers: 16, KVHeads: 8, HeadDim: 64},
	// ~3B: Llama 3.2 3B (28 layers, 8 KV heads, head_dim 128).
	{ParamsB: 3.2, Layers: 28, KVHeads: 8, HeadDim: 128},
	// ~8B: Llama 3.1 8B (32 layers, 8 KV heads, head_dim 128).
	{ParamsB: 8.0, Layers: 32, KVHeads: 8, HeadDim: 128},
	// ~14B: Qwen2.5 14B (48 layers, 8 KV heads, head_dim 128).
	{ParamsB: 14.8, Layers: 48, KVHeads: 8, HeadDim: 128},
	// ~32B: Qwen2.5 32B (64 layers, 8 KV heads, head_dim 128).
	{ParamsB: 32.8, Layers: 64, KVHeads: 8, HeadDim: 128},
	// ~70B: Llama 3.1 70B (80 layers, 8 KV heads, head_dim 128).
	{ParamsB: 70.6, Layers: 80, KVHeads: 8, HeadDim: 128},
	// ~120B: Mistral Large 2 123B (88 layers, 8 KV heads, head_dim 128).
	{ParamsB: 123, Layers: 88, KVHeads: 8, HeadDim: 128},
	// ~405B: Llama 3.1 405B (126 layers, 8 KV heads, head_dim 128). Extra
	// anchor so that machines with 256 GB+ do not extrapolate blindly.
	{ParamsB: 405, Layers: 126, KVHeads: 8, HeadDim: 128},
}

// ShapeFor returns the assumed shape for a model of paramsB billion
// parameters. It interpolates linearly between neighbouring rows of
// shapeTable. Below the smallest row it scales layer count down in
// proportion (sub-1B models are shallower). Above the largest row it holds
// that row's shape. The result grows monotonically with paramsB, which the
// binary search in MaxParams relies on.
func ShapeFor(paramsB float64) Shape {
	first, last := shapeTable[0], shapeTable[len(shapeTable)-1]
	switch {
	case paramsB <= 0:
		return Shape{ParamsB: 0, KVHeads: first.KVHeads, HeadDim: first.HeadDim}
	case paramsB < first.ParamsB:
		s := first
		s.ParamsB = paramsB
		s.Layers = first.Layers * paramsB / first.ParamsB
		return s
	case paramsB >= last.ParamsB:
		s := last
		s.ParamsB = paramsB
		return s
	}
	for i := 1; i < len(shapeTable); i++ {
		lo, hi := shapeTable[i-1], shapeTable[i]
		if paramsB <= hi.ParamsB {
			t := (paramsB - lo.ParamsB) / (hi.ParamsB - lo.ParamsB)
			lerp := func(a, b float64) float64 { return a + t*(b-a) }
			return Shape{
				ParamsB: paramsB,
				Layers:  lerp(lo.Layers, hi.Layers),
				KVHeads: lerp(lo.KVHeads, hi.KVHeads),
				HeadDim: lerp(lo.HeadDim, hi.HeadDim),
			}
		}
	}
	return last // unreachable
}

// KVBytesPerToken is the FP16 KV-cache cost of one token of context:
// 2 (K and V) × layers × kv_heads × head_dim × 2 bytes.
func (s Shape) KVBytesPerToken() float64 {
	return 2 * s.Layers * s.KVHeads * s.HeadDim * 2
}
