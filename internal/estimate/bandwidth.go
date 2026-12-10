package estimate

import "strings"

// Peak memory bandwidth tables in GB/s (decimal), used for the tok/s estimate.
//
// VERIFY: these values were compiled from vendor spec sheets and public
// reviews and have not all been checked against official sources. Binned or
// cut-down variants (fewer GPU cores, narrower memory bus) can be lower. When
// a chip or GPU is not listed, llmcap prints "n/a" and does not guess.

// appleBandwidth is keyed by chip name as returned by hw.ParseAppleChip.
var appleBandwidth = map[string]float64{
	"M1": 68.25, "M1 Pro": 200, "M1 Max": 400, "M1 Ultra": 800,
	"M2": 100, "M2 Pro": 200, "M2 Max": 400, "M2 Ultra": 800,
	"M3": 100, "M3 Pro": 150,
	"M3 Max":   400, // VERIFY: the 30-core-GPU M3 Max is 300 GB/s
	"M3 Ultra": 819,
	"M4":       120, "M4 Pro": 273,
	"M4 Max": 546, // VERIFY: the 32-core-GPU M4 Max is 410 GB/s
	"M5":     153,
}

// gpuBandwidth is matched against normalised GPU names (see normaliseGPU)
// on word boundaries; the longest matching key wins, so "rtx 4090 laptop"
// beats "rtx 4090" and "l40s" beats "l4".
var gpuBandwidth = map[string]float64{
	// NVIDIA GeForce: desktop
	"rtx 5090": 1792, "rtx 5080": 960, "rtx 5070 ti": 896, "rtx 5070": 672,
	"rtx 5060 ti": 448, "rtx 5060": 448,
	"rtx 4090": 1008, "rtx 4080 super": 736, "rtx 4080": 717,
	"rtx 4070 ti super": 672, "rtx 4070 ti": 504, "rtx 4070 super": 504, "rtx 4070": 504,
	"rtx 4060 ti": 288, "rtx 4060": 272,
	"rtx 3090 ti": 1008, "rtx 3090": 936, "rtx 3080 ti": 912, "rtx 3080": 760,
	"rtx 3070 ti": 608, "rtx 3070": 448, "rtx 3060 ti": 448, "rtx 3060": 360,
	"rtx 2080 ti": 616, "titan rtx": 672,
	// NVIDIA GeForce: laptop (names end in "Laptop GPU")
	"rtx 4090 laptop": 576, "rtx 4080 laptop": 432, "rtx 4070 laptop": 256,
	"rtx 3080 laptop": 448, "rtx 3080 ti laptop": 512,
	// NVIDIA workstation
	"rtx 6000 ada": 960, "rtx a6000": 768, "rtx a5000": 768, "rtx a4000": 448,
	"rtx pro 6000": 1792,
	// NVIDIA data centre
	"h200": 4800, "h100 nvl": 3900, "h100 80gb hbm3": 3350, "h100 sxm": 3350,
	"h100 pcie": 2000, "h100": 2000,
	"a100 sxm4 80gb": 2039, "a100 80gb pcie": 1935, "a100": 1555,
	"l40s": 864, "l40": 864, "l4": 300, "a10": 600, "a10g": 600,
	"t4": 320, "v100": 900,
	// AMD Radeon
	"rx 7900 xtx": 960, "rx 7900 xt": 800, "rx 7900 gre": 576,
	"rx 7800 xt": 624, "rx 7700 xt": 432, "rx 7600": 288,
	"rx 9070 xt": 640, "rx 9070": 640,
	"rx 6950 xt": 576, "rx 6900 xt": 512, "rx 6800 xt": 512, "rx 6800": 512,
	"rx 6700 xt":       384,
	"radeon pro w7900": 864, "radeon pro w7800": 576,
	// AMD Instinct
	"mi300x": 5300, "mi250x": 3277, "mi250": 3277, "mi210": 1638, "mi100": 1229,
}

// AppleBandwidth returns peak bandwidth for an Apple chip, or 0 if unknown.
func AppleBandwidth(chip string) float64 {
	return appleBandwidth[chip]
}

// normaliseGPU lower-cases a name and turns punctuation into spaces:
// "NVIDIA A100-SXM4-80GB" becomes "nvidia a100 sxm4 80gb".
func normaliseGPU(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// GPUBandwidth returns peak bandwidth for a GPU by name, or 0 if unknown.
func GPUBandwidth(name string) float64 {
	n := " " + normaliseGPU(name) + " "
	best, bestLen := 0.0, 0
	for k, v := range gpuBandwidth {
		if len(k) > bestLen && strings.Contains(n, " "+k+" ") {
			best, bestLen = v, len(k)
		}
	}
	return best
}

// MultiGPUBandwidth gives the effective bandwidth for a model split by
// layers across GPUs. Layers run one GPU after another, so the slowest card
// dominates, and its bandwidth is the estimate. Returns 0 if any GPU is
// unknown.
func MultiGPUBandwidth(bandwidths []float64) float64 {
	if len(bandwidths) == 0 {
		return 0
	}
	min := bandwidths[0]
	for _, b := range bandwidths {
		if b <= 0 {
			return 0
		}
		if b < min {
			min = b
		}
	}
	return min
}
