package output

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/Naveenchand06/llmcap/internal/estimate"
	"github.com/Naveenchand06/llmcap/internal/hw"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
)

type painter bool

// paint wraps a whole, already-aligned line in a colour so tabwriter's width
// calculation is never thrown off by escape codes.
func (p painter) paint(code, s string) string {
	if !p || s == "" {
		return s
	}
	return code + s + ansiReset
}

func modeColour(m estimate.Mode) string {
	switch m {
	case estimate.ModeGPU:
		return ansiGreen
	case estimate.ModePartial:
		return ansiYellow
	}
	return ansiCyan
}

// RenderText writes the human-readable report.
func RenderText(w io.Writer, r Report, colour bool) error {
	p := painter(colour)
	var out strings.Builder

	out.WriteString(p.paint(ansiBold, "llmcap "+r.Version+": largest local LLM this machine can run") + "\n\n")

	out.WriteString(p.paint(ansiBold, "Hardware") + "\n")
	out.WriteString(hardwareSummary(r))

	out.WriteString("\n" + p.paint(ansiBold, "Memory budgets") + "\n")
	var bb bytes.Buffer
	tw := tabwriter.NewWriter(&bb, 0, 0, 2, ' ', 0)
	for _, b := range r.Budgets {
		fmt.Fprintf(tw, "  %s\t%s\t(%s)\n", b.Mode, GB(b.Bytes), budgetBasis(b.Mode, r.Hardware))
	}
	tw.Flush()
	out.Write(bb.Bytes())
	out.WriteString("\n")

	out.WriteString(resultsTable(r, p))
	out.WriteString(p.paint(ansiDim, fmt.Sprintf("~TOK/S is for the model in the %s CTX column. Estimates only: weights + FP16 KV cache + overhead.",
		CtxLabel(r.RefCtx))) + "\n")

	if notes := r.AllNotes(); len(notes) > 0 {
		out.WriteString("\n" + p.paint(ansiBold, "Notes") + "\n")
		for _, n := range notes {
			out.WriteString(p.paint(ansiDim, "  - "+n) + "\n")
		}
	}

	out.WriteString("\n" + p.paint(ansiBold+ansiGreen, RecommendationLine(r.Recommendation)) + "\n")
	_, err := io.WriteString(w, out.String())
	return err
}

func hardwareSummary(r Report) string {
	info := r.Hardware
	var bb bytes.Buffer
	tw := tabwriter.NewWriter(&bb, 0, 0, 2, ' ', 0)

	osName := map[string]string{"darwin": "macOS", "linux": "Linux"}[info.OS]
	if osName == "" {
		osName = info.OS
	}
	fmt.Fprintf(tw, "  OS\t%s (%s)\n", osName, info.Arch)
	fmt.Fprintf(tw, "  CPU\t%s%s\n", info.CPUModel, coreSummary(info))

	if info.AppleSilicon {
		fmt.Fprintf(tw, "  Memory\t%s unified, %s GPU-usable (%s)\n",
			GB(float64(info.RAMBytes)), GB(float64(info.GPUUsableBytes)), info.GPUUsableSource)
	} else {
		mem := GB(float64(info.RAMBytes)) + " total"
		if info.AvailableBytes > 0 {
			mem += ", " + GB(float64(info.AvailableBytes)) + " available"
		}
		if info.RAMBandwidthGBps > 0 {
			mem += fmt.Sprintf(", ~%.0f GB/s measured", info.RAMBandwidthGBps)
		}
		fmt.Fprintf(tw, "  RAM\t%s\n", mem)
	}

	switch len(info.GPUs) {
	case 0:
		fmt.Fprintf(tw, "  GPUs\tnone detected\n")
	default:
		fmt.Fprintf(tw, "  GPUs\t%d\n", len(info.GPUs))
		for i, g := range info.GPUs {
			line := g.Name
			if g.Unified {
				line += ", unified memory"
			} else {
				line += ", " + GB(float64(g.VRAMBytes)) + " VRAM"
				if g.UsedBytes > 0 {
					line += " (" + GB(float64(g.UsedBytes)) + " in use)"
				}
			}
			if i < len(r.GPUBandwidth) && r.GPUBandwidth[i] > 0 {
				line += fmt.Sprintf(", ~%.0f GB/s", r.GPUBandwidth[i])
			} else {
				line += ", bandwidth unknown"
			}
			fmt.Fprintf(tw, "    [%d]\t%s\n", g.Index, line)
		}
	}
	if !info.AppleSilicon && (len(info.GPUs) > 0 || info.VRAMOverride > 0) {
		total := GB(float64(info.TotalVRAM())) + " total"
		if info.VRAMOverride > 0 {
			total += " (set by --vram)"
		}
		fmt.Fprintf(tw, "  VRAM\t%s\n", total)
	}
	tw.Flush()
	return bb.String()
}

func coreSummary(info hw.Info) string {
	var parts []string
	if info.PhysicalCores > 0 {
		s := fmt.Sprintf("%d cores", info.PhysicalCores)
		if info.PerfCores > 0 {
			s += fmt.Sprintf(" (%dP + %dE)", info.PerfCores, info.EfficiencyCore)
		}
		parts = append(parts, s)
	}
	if info.LogicalCores > 0 && info.LogicalCores != info.PhysicalCores {
		parts = append(parts, fmt.Sprintf("%d threads", info.LogicalCores))
	}
	if len(parts) == 0 {
		return ""
	}
	return ", " + strings.Join(parts, ", ")
}

// resultsTable renders the QUANT | ctx... | MODE | ~TOK/S table. Each cell
// gets a leading space and tabwriter's Debug flag draws the "|" separators.
func resultsTable(r Report, p painter) string {
	var bb bytes.Buffer
	tw := tabwriter.NewWriter(&bb, 0, 0, 1, ' ', tabwriter.Debug)
	header := []string{"QUANT"}
	for _, c := range r.Ctxs {
		header = append(header, " "+CtxLabel(c)+" CTX")
	}
	header = append(header, " MODE", " ~TOK/S")
	fmt.Fprintln(tw, strings.Join(header, "\t"))

	for i, row := range r.Rows {
		if i > 0 && row.Mode != r.Rows[i-1].Mode {
			// Separator between modes keeps tabwriter columns aligned.
			sep := make([]string, len(header))
			fmt.Fprintln(tw, strings.Join(sep, "\t"))
		}
		cells := []string{row.Quant.Name}
		for _, c := range row.Cells {
			cells = append(cells, " "+ParamsLabel(c.MaxParamsB))
		}
		tok := TokLabel(row.TokPerSec)
		if ref, ok := row.Cell(r.RefCtx); ok && ref.MaxParamsB <= 0 {
			tok = "-"
		}
		cells = append(cells, " "+string(row.Mode), " "+tok)
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	tw.Flush()

	lines := strings.Split(strings.TrimRight(bb.String(), "\n"), "\n")
	var out strings.Builder
	rowIdx := 0
	for i, line := range lines {
		line = strings.TrimRight(line, " ")
		switch {
		case i == 0:
			line = p.paint(ansiBold, line)
		case strings.Trim(line, " |") == "":
			line = "" // mode separator
		default:
			line = p.paint(modeColour(r.Rows[rowIdx].Mode), line)
			rowIdx++
		}
		out.WriteString(line + "\n")
	}
	return out.String()
}

// RecommendationLine is the final one-line summary.
func RecommendationLine(rec estimate.Recommendation) string {
	if !rec.Found {
		return "Best fit: nothing fits; even a 0.1B model exceeds the memory budget"
	}
	s := fmt.Sprintf("Best fit: ~%s at %s (%s ctx, %s", ParamsLabel(rec.MaxParamsB), rec.Quant, CtxLabel(rec.Ctx), rec.Mode)
	if rec.TokPerSec > 0 {
		s += ", " + TokLabel(rec.TokPerSec) + " tok/s"
	}
	return s + ")"
}
