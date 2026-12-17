package analysis

import (
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Timing is the input that determines a result's earliest ready time.
// Start and Ready are cycles when every latency is known, steps otherwise.
type Timing struct {
	Start, Ready int
	From         int // absolute producer row, or -1 for an input available at entry
	Mask         disasm.ByteMask
	Input        disasm.Register
	Critical     bool
}

// Analyze only a selected run in one block.
type CriticalPath struct {
	Upper, Fallback bool
	Incomplete      string // first instruction with missing or partial effects
	Rows            []int
	Timeline        []Timing // in selection order
	Cycles          int
	Count           int
	Timed           int
	Ports           int
	Pressure        float64
	Group           string
}

func estimate(insts []disasm.Inst, inputs [][]Dependency, perf []Measurement, first, last int) CriticalPath {
	var path CriticalPath
	if first < 0 || last >= len(insts) || last < first {
		return path
	}
	path.Count = last - first + 1
	groups := map[string]int{}
	for i := first; i <= last; i++ {
		e := insts[i].Effects
		if e == nil && insts[i].Text == "" || e != nil && i < last && e.Flow != "" {
			return CriticalPath{}
		}
		if e == nil || e.Partial != "" {
			if path.Incomplete == "" {
				path.Incomplete = insts[i].Text
			}
			continue
		}
		p := perf[i]
		if !p.Known {
			continue
		}
		if p.HasLatency {
			path.Timed++
		}
		if addPorts(groups, p.Ports) {
			path.Ports++
		}
	}
	if path.Incomplete != "" {
		return CriticalPath{Incomplete: path.Incomplete}
	}
	path.Pressure, path.Group = portPressure(groups)
	// Never mix cycles and instruction counts. If timings are incomplete,
	// weight every instruction equally and show only the chain length.
	path.Timeline = make([]Timing, path.Count)
	end := first
	for i := first; i <= last; i++ {
		row := &path.Timeline[i-first]
		row.From = -1
		best := 1
		timed := path.Timed == path.Count
		if timed {
			best = perf[i].Latency
			path.Upper = path.Upper || perf[i].Upper
		}
		// Inputs ready at entry can still dominate a shorter chain.
		for _, in := range inputs[i] {
			if in.From < first {
				continue
			}
			cost := 1
			if timed {
				cycles, upper, exact := perf[i].InputLatency(insts[i].Effects, in.Register)
				cost = cycles
				path.Upper = path.Upper || upper
				path.Fallback = path.Fallback || !exact
			}
			start := path.Timeline[in.From-first].Ready
			if score := start + cost; score > best || score == best && row.From < 0 {
				row.Start, row.From = start, in.From
				row.Input, row.Mask = in.Register, in.Mask
				best = score
			}
		}
		row.Ready = best
		if longest := path.Timeline[end-first].Ready; best > longest || row.From >= 0 && best == longest {
			end = i
		}
	}
	if path.Timed == path.Count {
		path.Cycles = path.Timeline[end-first].Ready
	}
	for i := end; i >= first; i = path.Timeline[i-first].From {
		path.Timeline[i-first].Critical = true
		path.Rows = append(path.Rows, i)
	}
	slices.Reverse(path.Rows)
	return path
}

// Intel port expressions use one hexadecimal digit per port. Other
// formats (e.g. Zen's FP and ALU groups) have different semantics.
func addPorts(groups map[string]int, expr string) bool {
	if expr == "" {
		return false
	}
	pending := make(map[string]int)
	for term := range strings.SplitSeq(expr, "+") {
		num, ports, ok := strings.Cut(term, "*p")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n <= 0 || ports == "" || strings.Trim(ports, "0123456789ABCDEF") != "" {
			return false
		}
		pending[ports] += n
	}
	for ports, n := range pending {
		groups[ports] += n
	}
	return true
}

func portPressure(groups map[string]int) (pressure float64, bottleneck string) {
	// Each micro-op restricted to a subset of a group must use one of
	// that group's ports. Consider the observed groups and their subsets.
	for group := range groups {
		used := 0
		for ports, count := range groups {
			if strings.Trim(ports, group) == "" {
				used += count
			}
		}
		demand := float64(used) / float64(len(group))
		if demand > pressure || demand == pressure && group < bottleneck {
			pressure, bottleneck = demand, group
		}
	}
	return pressure, bottleneck
}
