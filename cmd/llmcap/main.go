// Command llmcap prints the largest local LLM this machine can run at each
// common quantization.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
	"github.com/Naveenchand06/llmcap/internal/output"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// defaultCtxs are the context sizes always shown; 32K is the reference for
// tok/s and the recommendation unless --ctx is given.
var defaultCtxs = []int{4 << 10, 32 << 10, 128 << 10}

const defaultRefCtx = 32 << 10

const usage = `llmcap: estimate the largest local LLM this machine can run.

Usage:
  llmcap [flags]

Flags:
  --json             machine-readable output (hardware + results)
  --vram SIZE        override detected VRAM, e.g. 24G (GPU-usable memory on Apple Silicon)
  --ram SIZE         override system RAM, e.g. 64G (treated as fully available)
  --ctx SIZE[,SIZE]  also evaluate these context sizes, e.g. 64k; the first becomes
                     the reference for ~TOK/S and the recommendation
  --quant LIST       limit quantizations, e.g. Q4_K_M,Q8_0
                     (FP16, Q8_0, Q6_K, Q5_K_M, Q4_K_M, Q3_K_M)
  --no-color         disable coloured output (also honours NO_COLOR)
  --version          print version and exit
  --help             show this help

Sizes accept K/M/G/T suffixes (binary: 1G = 1024 MiB); a bare number is bytes
for --vram/--ram and tokens for --ctx.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, detect))
}

// detect inspects the machine and measures RAM bandwidth, which the speed
// estimate needs for CPU-only and partial-offload runs.
func detect() hw.Info {
	info := hw.Detect()
	free := info.AvailableBytes
	if free == 0 {
		free = info.RAMBytes
	}
	info.RAMBandwidthGBps = hw.MeasureRAMBandwidth(free)
	return info
}

type options struct {
	json, noColor, version bool
	vram, ram              uint64
	ctxs                   []int
	quants                 []estimate.Quant
}

func parseFlags(args []string, stderr io.Writer) (options, error) {
	var o options
	var vram, ram, ctx, quant string
	fs := flag.NewFlagSet("llmcap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	fs.BoolVar(&o.json, "json", false, "")
	fs.BoolVar(&o.noColor, "no-color", false, "")
	fs.BoolVar(&o.version, "version", false, "")
	fs.StringVar(&vram, "vram", "", "")
	fs.StringVar(&ram, "ram", "", "")
	fs.StringVar(&ctx, "ctx", "", "")
	fs.StringVar(&quant, "quant", "", "")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q (see --help)", fs.Arg(0))
	}
	var err error
	if vram != "" {
		if o.vram, err = ParseSize(vram); err != nil || o.vram == 0 {
			return o, fmt.Errorf("--vram: invalid size %q", vram)
		}
	}
	if ram != "" {
		if o.ram, err = ParseSize(ram); err != nil || o.ram == 0 {
			return o, fmt.Errorf("--ram: invalid size %q", ram)
		}
	}
	if ctx != "" {
		for _, c := range strings.Split(ctx, ",") {
			n, err := ParseCtx(c)
			if err != nil {
				return o, fmt.Errorf("--ctx: %v", err)
			}
			o.ctxs = append(o.ctxs, n)
		}
	}
	o.quants = estimate.Quants
	if quant != "" {
		if o.quants, err = estimate.ParseQuants(quant); err != nil {
			return o, fmt.Errorf("--quant: %v", err)
		}
	}
	return o, nil
}

func run(args []string, stdout, stderr io.Writer, detect func() hw.Info) int {
	o, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, "llmcap:", err)
		return 2
	}
	if o.version {
		fmt.Fprintln(stdout, "llmcap", version)
		return 0
	}

	info := detect()
	var notes []string
	if o.ram > 0 {
		info.RAMBytes, info.AvailableBytes = o.ram, o.ram
		notes = append(notes, "RAM set by --ram and treated as fully available")
		if info.AppleSilicon && o.vram == 0 {
			info.RecomputeGPUUsable()
		}
	}
	if o.vram > 0 {
		if info.AppleSilicon {
			info.ApplyGPUUsable(o.vram, "set by --vram")
		} else {
			info.VRAMOverride = o.vram
		}
	}

	ctxs, refCtx := contexts(o.ctxs)
	bandwidths, gpuBW := bandwidths(info, o.vram > 0 && !info.AppleSilicon)
	switch {
	case info.AppleSilicon && gpuBW == 0 && info.RAMBandwidthGBps > 0:
		// Unknown chip: the CPU-side measurement is a lower bound for the GPU.
		gpuBW = info.RAMBandwidthGBps
		notes = append(notes, fmt.Sprintf("%s is not in the bandwidth table; ~TOK/S uses the measured ~%.0f GB/s, so the GPU may be faster",
			chipName(info), gpuBW))
	case gpuBW == 0 && info.TotalVRAM() > 0:
		notes = append(notes, "GPU memory bandwidth unknown, so GPU ~TOK/S shows n/a")
	case o.vram > 0 && !info.AppleSilicon && gpuBW > 0:
		notes = append(notes, fmt.Sprintf("~TOK/S uses the bandwidth of the detected GPU (~%.0f GB/s), not of the card you set with --vram",
			gpuBW))
	}
	if info.RAMBandwidthGBps > 0 && o.ram > 0 {
		notes = append(notes, fmt.Sprintf("CPU-only and partial-offload ~TOK/S use this machine's measured RAM bandwidth (~%.0f GB/s), not the machine you set with --ram",
			info.RAMBandwidthGBps))
	}

	budgets := estimate.Budgets(estimate.Machine{
		AppleSilicon:     info.AppleSilicon,
		GPUBytes:         info.TotalVRAM(),
		DiscreteGPU:      info.HasDiscreteGPU(),
		RAMBytes:         info.RAMBytes,
		AvailableBytes:   info.AvailableBytes,
		GPUBandwidthGBps: gpuBW,
		RAMBandwidthGBps: info.RAMBandwidthGBps,
	})
	if info.RAMBytes == 0 && info.TotalVRAM() == 0 {
		notes = append(notes, "no memory detected; pass --ram (and --vram) to describe the machine")
	}
	rows := estimate.Plan(budgets, o.quants, ctxs, refCtx)

	r := output.Report{
		Version:        version,
		Hardware:       info,
		GPUBandwidth:   bandwidths,
		Budgets:        budgets,
		Ctxs:           ctxs,
		RefCtx:         refCtx,
		Rows:           rows,
		Recommendation: estimate.Recommend(rows, ctxs, refCtx),
		Notes:          notes,
	}
	if o.json {
		err = output.RenderJSON(stdout, r)
	} else {
		err = output.RenderText(stdout, r, useColour(o.noColor, stdout))
	}
	if err != nil {
		fmt.Fprintln(stderr, "llmcap:", err)
		return 1
	}
	return 0
}

// contexts merges custom sizes into the defaults (sorted, deduplicated). The
// first custom size becomes the reference context.
func contexts(custom []int) ([]int, int) {
	ref := defaultRefCtx
	if len(custom) > 0 {
		ref = custom[0]
	}
	seen := map[int]bool{}
	var out []int
	for _, c := range append(append([]int{}, defaultCtxs...), custom...) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Ints(out)
	return out, ref
}

// bandwidths looks up each GPU's peak bandwidth and the effective figure
// for the GPU budget. With a --vram override on a non-Apple machine the
// detected cards may not be what the user is modelling, so speed is unknown
// unless they still have a detected, recognised GPU.
func bandwidths(info hw.Info, vramOverride bool) ([]float64, float64) {
	per := make([]float64, len(info.GPUs))
	for i, g := range info.GPUs {
		if g.Vendor == "apple" {
			per[i] = estimate.AppleBandwidth(info.Chip)
		} else {
			per[i] = estimate.GPUBandwidth(g.Name)
		}
	}
	if info.AppleSilicon {
		return per, estimate.AppleBandwidth(info.Chip)
	}
	if vramOverride && len(per) == 0 {
		return per, 0
	}
	return per, estimate.MultiGPUBandwidth(per)
}

func chipName(info hw.Info) string {
	if info.Chip != "" {
		return "Apple " + info.Chip
	}
	return "This Apple chip"
}

func useColour(disabled bool, w io.Writer) bool {
	if disabled || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// ParseSize parses "24G", "24GB", "24GiB", "512m", "1.5T" or a byte count.
// Suffixes are binary (1G = 2^30 bytes), matching how tools report memory.
func ParseSize(s string) (uint64, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimSuffix(s, "IB"), "B")
	mult := 1.0
	if n := len(s); n > 0 {
		switch s[n-1] {
		case 'K':
			mult = 1 << 10
		case 'M':
			mult = 1 << 20
		case 'G':
			mult = 1 << 30
		case 'T':
			mult = 1 << 40
		}
		if mult != 1 {
			s = s[:n-1]
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid size")
	}
	return uint64(v * mult), nil
}

// ParseCtx parses a context length: "64k" = 65536 tokens, "1m" = 1048576, "8192".
func ParseCtx(s string) (int, error) {
	orig := s
	s = strings.ToUpper(strings.TrimSpace(s))
	mult := 1
	switch {
	case strings.HasSuffix(s, "K"):
		mult, s = 1<<10, strings.TrimSuffix(s, "K")
	case strings.HasSuffix(s, "M"):
		mult, s = 1<<20, strings.TrimSuffix(s, "M")
	}
	v, err := strconv.ParseFloat(s, 64)
	n := int(v * float64(mult))
	if err != nil || n < 1 || n > 16<<20 {
		return 0, fmt.Errorf("invalid context size %q (e.g. 8192, 64k, 1m)", orig)
	}
	return n, nil
}
