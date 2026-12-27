<p align="center">
  <img src="assets/logo.svg" alt="llmcap logo" width="96" height="96">
</p>

<h1 align="center">llmcap</h1>

<p align="center">
  <strong>Know what fits before you download.</strong><br>
  The largest local LLM your machine can run.
</p>

<p align="center">
  <a href="https://www.youtube.com/watch?v=jKTyYmK4Vik">
    <img src="site/public/video.jpg" alt="Watch the llmcap video" width="640">
  </a>
  <br>
  <a href="https://www.youtube.com/watch?v=jKTyYmK4Vik">▶ Watch llmcap in one minute</a>
</p>

`llmcap` inspects your machine and prints the **largest local LLM** (in billions
of parameters) it can run at each common quantization, for 4K, 32K and 128K
context, with a rough tokens-per-second estimate.

It is a single static Go binary with no dependencies. It makes no network
calls and uses no model catalog. A quarter-second RAM benchmark gives the
CPU-side speed estimate. It answers "how big a model fits?",
not "which model should I download?".

```
$ llmcap
llmcap v0.1.1: largest local LLM this machine can run

Hardware
  OS    Linux (amd64)
  CPU   QEMU Virtual CPU version 2.5+, 2 cores
  RAM   3.8 GB total, 0.9 GB available, ~14 GB/s measured
  GPUs  none detected

Memory budgets
  CPU-only  0.7 GB  (80% of available RAM)

QUANT  | 4K CTX | 32K CTX | 128K CTX | MODE     | ~TOK/S
FP16   | 0.1B   | -       | -        | CPU-only | -
Q8_0   | 0.1B   | 0.1B    | -        | CPU-only | ~105
Q6_K   | 0.2B   | 0.1B    | -        | CPU-only | ~137
Q5_K_M | 0.2B   | 0.1B    | -        | CPU-only | ~157
Q4_K_M | 0.3B   | 0.1B    | -        | CPU-only | ~185
Q3_K_M | 0.3B   | 0.1B    | -        | CPU-only | ~229
~TOK/S is for the model in the 32K CTX column. Estimates only: weights + FP16 KV cache + overhead.

Notes
  - nvidia-smi not found; skipped NVIDIA GPU detection
  - rocm-smi not found and no AMD VRAM in sysfs; skipped AMD GPU detection

Best fit: ~0.1B at Q4_K_M (32K ctx, CPU-only, ~185 tok/s)
```

A machine with two RTX 3090s and 64 GB of RAM (from the test suite) looks like this:

```
QUANT  | 4K CTX | 32K CTX | 128K CTX | MODE            | ~TOK/S
Q8_0   | 42.5B  | 36B     | 19.5B    | GPU             | ~15
Q4_K_M | 74B    | 61B     | 28B      | GPU             | ~15
...
Q4_K_M | 138.5B | 123B    | 75.5B    | Partial offload | ~1.3

Best fit: ~61B at Q4_K_M (32K ctx, GPU, ~15 tok/s)
```

`-` means nothing fits. `n/a` means the memory bandwidth is unknown, so llmcap
doesn't guess a speed.

## Install

**Homebrew** (macOS and Linux):

```sh
brew install Naveenchand06/tap/llmcap
```

**Install script** (macOS and Linux). It downloads the latest release, checks
its SHA-256 and installs to `/usr/local/bin`, or `~/.local/bin` without sudo:

```sh
curl -fsSL https://raw.githubusercontent.com/Naveenchand06/llmcap/main/install.sh | sh
```

Set `LLMCAP_VERSION=v0.1.0` to pin a version, or `LLMCAP_INSTALL_DIR` to
choose where it goes.

You can also download a binary from the releases page, or build from
source (Go 1.22+):

```sh
make build            # → bin/llmcap
make cross            # → bin/llmcap-{darwin,linux}-{amd64,arm64}
```

Or with Go: `go install github.com/Naveenchand06/llmcap/cmd/llmcap@latest`.

Supported: macOS (Apple Silicon and Intel) and Linux, on amd64 and arm64.

## Usage

```
llmcap [flags]

  --json             machine-readable output (hardware + results)
  --vram SIZE        override detected VRAM, e.g. 24G (GPU-usable memory on Apple Silicon)
  --ram SIZE         override system RAM, e.g. 64G (treated as fully available)
  --ctx SIZE[,SIZE]  also evaluate these context sizes, e.g. 64k; the first becomes
                     the reference for ~TOK/S and the recommendation
  --quant LIST       limit quantizations, e.g. Q4_K_M,Q8_0
  --no-color         disable coloured output (also honours NO_COLOR)
  --version, --help
```

`--vram` and `--ram` also let you plan for hardware you don't own yet:
`llmcap --vram 48G --ram 128G`.

## How it detects hardware

| | macOS | Linux |
|---|---|---|
| CPU | `sysctl machdep.cpu.brand_string`, `hw.perflevel{0,1}.physicalcpu` (falls back to `hw.physicalcpu`) | `/proc/cpuinfo`, `runtime.NumCPU` |
| RAM | `sysctl hw.memsize` | `MemTotal` / `MemAvailable` in `/proc/meminfo` |
| GPU | Apple Silicon: unified memory. GPU-usable = `iogpu.wired_limit_mb` if set, else 2/3 of RAM (≤ 36 GB) or 3/4 (above) | NVIDIA: `nvidia-smi --query-gpu=name,memory.total,memory.used`. AMD: `rocm-smi --showmeminfo vram --json`, falling back to `/sys/class/drm/card*/device/mem_info_vram_total` |

Multiple GPUs are listed individually and summed. If a tool is missing or
fails, llmcap carries on and prints a note. It never crashes over a missing
tool. AMD devices with under 1 GB of "VRAM" are treated as integrated and
ignored.

## The formula

```
total    = weights + kv_cache + overhead
weights  = params × bits_per_weight / 8
kv_cache = 2 × layers × kv_heads × head_dim × context × 2 bytes      (K and V, FP16)
overhead = 10% of weights + 0.5 GB
```

| Quant | FP16 | Q8_0 | Q6_K | Q5_K_M | Q4_K_M | Q3_K_M |
|---|---|---|---|---|---|---|
| bits/weight | 16 | 8.5 | 6.56 | 5.69 | 4.85 | 3.91 |

**Architecture.** llmcap is model-agnostic, so it infers `layers`, `kv_heads`
and `head_dim` from the parameter count. It interpolates linearly between
typical grouped-query-attention shapes (Llama 3.2 1B/3B, Llama 3.1 8B/70B/405B,
Qwen2.5 14B/32B, Mistral Large 123B). See
[`internal/estimate/shapes.go`](internal/estimate/shapes.go).

**Search.** For each quantization and context size, a binary search over
0.5B steps finds the largest parameter count whose total fits the budget.
Below 0.5B it checks 0.1B steps, down to 0.1B.

**Budgets and run modes.**

| Mode | Budget |
|---|---|
| GPU | total VRAM (Linux) or GPU-usable unified memory (Apple Silicon) |
| Partial offload | VRAM + 80% of `MemAvailable` (machines with a discrete GPU) |
| CPU-only | 80% of `MemAvailable` (Linux) or 80% of RAM (Intel Mac) |

**Speed.** Decoding is memory-bound: every token reads all the weights once.

```
GPU:      tok/s ≈ gpu_bandwidth_GBps × 0.6 / weights_GB
CPU-only: tok/s ≈ measured_ram_GBps × 0.8 / weights_GB
Partial:  1 / tok/s = gpu_share × weights / (gpu_bw × 0.6) + (1 − gpu_share) × weights / (ram_bw × 0.8)
```

GPU bandwidth comes from built-in tables of Apple chips and common NVIDIA/AMD
GPUs ([`internal/estimate/bandwidth.go`](internal/estimate/bandwidth.go)).
With several GPUs, the slowest card's bandwidth is used, since a layer split
runs the cards in sequence. System RAM bandwidth is **measured**: llmcap
reads a 256 MB buffer from every core for about a quarter of a second
([`internal/hw/membw.go`](internal/hw/membw.go)). The 0.8 factor is higher
than the GPU's 0.6 because that figure is already sustained, not a
spec-sheet peak. For partial offload, the GPU holds VRAM ÷ model size of the
weights and each token reads both parts in turn.

An Apple chip missing from the table falls back to the measured figure,
which understates the GPU. A GPU missing from the table shows `n/a`.
With `--vram` or `--ram`, speeds still come from this machine's GPU and RAM,
and llmcap prints a note saying so. The speed shown is for the model in the
reference context column (32K, or the first `--ctx`). Very small models are
limited by the CPU, not memory, so treat their speed as an upper bound.

**Recommendation.** It uses the fastest mode first, at the reference context
(falling back to smaller ones), and prefers Q4_K_M, then Q5_K_M, Q6_K, Q8_0,
Q3_K_M and FP16.

"GB" means GiB (2^30 bytes) throughout. Bandwidth is in decimal GB/s.

## Assumptions and limits

- **These are estimates.** Real usage varies by runtime (llama.cpp, MLX,
  vLLM, Ollama), batch size, compute buffers and driver overhead. Leave some
  headroom.
- **GQA shapes are assumed.** Older models with full multi-head attention
  (e.g. Llama 2 7B) need about 4× the KV cache estimated here. Models with MLA
  or sliding-window attention need less.
- **KV cache is FP16.** A quantized KV cache (`-ctk q8_0` etc.) roughly
  halves that term.
- **Dense models.** For mixture-of-experts models, read the result as the
  *total* parameter count that fits in memory. Speed will be much higher than
  shown, because only the active experts are read per token.
- **Bandwidth tables need verifying.** They come from spec sheets and
  reviews. Binned variants (e.g. the 30-core M3 Max) are slower than listed.
- **GPU VRAM in use is not subtracted.** The budget is total VRAM. Close
  other GPU programs or pass `--vram`.
- Only macOS and Linux are supported. Windows and WSL nuances are not handled.

## Development

```sh
make test     # unit tests (parsers use captured outputs in internal/hw/testdata)
make vet
make cross    # static binaries for all four targets (CGO_ENABLED=0)
```

The detection code runs against two seams: a `Runner` for commands and an
`fs.FS` for `/proc` and `/sys`. As a result, the macOS and Linux logic are
both tested on any OS. Releases are built by GoReleaser
(`.goreleaser.yaml`) when a `v*` tag is pushed.

## License

MIT. See [LICENSE](LICENSE).
