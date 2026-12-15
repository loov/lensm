package analysis

import (
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Analyze only a selected run in one block.
type CriticalPath struct {
	Upper, Fallback bool
	Incomplete      string // first instruction with missing or partial effects
	Rows            []int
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
	scores := make([]int, path.Count)
	prev := make([]int, path.Count)
	end := first
	for i := first; i <= last; i++ {
		parent, best := -1, 1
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
			if score := scores[in.From-first] + cost; score > best || score == best && parent < 0 {
				parent, best = in.From, score
			}
		}
		prev[i-first], scores[i-first] = parent, best
		if scores[i-first] > scores[end-first] || parent >= 0 && scores[i-first] == scores[end-first] {
			end = i
		}
	}
	if path.Timed == path.Count {
		path.Cycles = scores[end-first]
	}
	for i := end; i >= first; i = prev[i-first] {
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
