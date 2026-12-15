package analysis

import (
	"cmp"
	"fmt"
	"slices"

	"loov.dev/lensm/internal/disasm"
	"loov.dev/lensm/internal/pprof"
)

type PerformanceFilter struct {
	Hidden     disasm.Mark
	MarkedOnly bool
}

type Observation struct {
	Row          int
	Title, Check string
	Flat, Below  int64
}

// The same sample can land here and pass through this call recursively.
func (o Observation) Weight() int64 { return max(o.Flat, o.Below) }

func (fn *Function) Observations(profile *pprof.Profile, cpu string, filter PerformanceFilter) []Observation {
	code := fn.Code()
	var rows []Observation
	costs := fn.Costs(cpu)
	samples := fn.Samples(profile)
	for i, ix := range code.Insts {
		marked := ix.Marks != 0
		ix.Marks &^= filter.Hidden
		if ix.Text == "" || ix.Marks == 0 && (marked || filter.MarkedOnly) {
			continue
		}
		o := Observation{Row: i}
		if profile != nil {
			o.Flat, o.Below = samples.Flat[i], samples.Below[i]
		}
		o.Title, o.Check = investigation(ix, costs[i])
		if h := fn.OptimizationHint(cpu, i); h.Title != "" {
			if o.Title == "" {
				o.Title, o.Check = h.Title, h.Check
			} else {
				o.Check += " " + h.Check
			}
		}
		if o.Title == "" {
			if o.Weight() <= 0 {
				continue
			}
			switch {
			case o.Below > o.Flat:
				o.Title, o.Check = "Call", "Follow the call to see which callee accounts for these samples."
			case ix.Effects != nil && ix.Effects.Load:
				o.Title, o.Check = "Load", "Check locality and address dependencies. Samples alone cannot identify cache misses."
			default:
				o.Title, o.Check = "Sampled instruction", "Inspect nearby instructions and dependencies. A sample can land after the work that caused a stall."
			}
		}
		rows = append(rows, o)
	}
	if profile != nil {
		slices.SortStableFunc(rows, func(a, b Observation) int { return cmp.Compare(b.Weight(), a.Weight()) })
	}
	return rows
}

func investigation(ix disasm.Inst, m Measurement) (title, check string) {
	switch {
	case ix.Marks&disasm.MarkAlloc != 0:
		return "Allocation", "Check escape notes and the allocation profile. Could this storage be reused?"
	case ix.Marks&disasm.MarkBoundsCheck != 0:
		if ix.Call != "" {
			return "Bounds failure", "Trace the incoming branch. This call runs only when a bounds check fails."
		}
		return "Bounds check", "Check whether a loop condition already proves the index is in range."
	case ix.Marks&disasm.MarkWriteBarrier != 0:
		return "Write barrier", "Look for repeated pointer writes on the hot path."
	case ix.Marks&disasm.MarkSpill != 0 && (ix.Effects == nil || ix.Effects.Store):
		return "Spill", "Find the matching stack reload. Check which values must stay live across this point."
	case ix.Marks&disasm.MarkReload != 0 && (ix.Effects == nil || ix.Effects.Load):
		return "Reload", "Trace this stack slot to its store. Check for register pressure around calls."
	}
	if ix.IndirectCall() {
		return "Indirect call", "Check which targets appear in the profile and whether the compiler can resolve the call."
	}
	if m.Known && m.Latency >= 8 {
		bound := ""
		if m.Upper {
			bound = "≤"
		}
		return fmt.Sprintf("%s · %s%d cycles", ix.Mnemonic, bound, m.Latency), "Reference latency on " + m.Arch + ". Check which later instructions wait for the result."
	}
	if ix.Operation() == disasm.OpDivide {
		return "Division", "Check whether the divisor changes inside the loop and whether later work needs the quotient."
	}
	return "", ""
}
