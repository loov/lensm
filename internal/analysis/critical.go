package analysis

import (
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Analyze only a selected run in one block. The path uses operand-form
// latency, which can overstate the latency of a particular input.
type CriticalPath struct {
	Incomplete          string // first instruction with missing or partial effects
	Rows                []int
	Cycles              int
	Count, Timed, Ports int
	Pressure            float64
	Group               string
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
		if demand > path.Pressure || demand == path.Pressure && group < path.Group {
			path.Pressure, path.Group = demand, group
		}
	}
	// Never mix cycles and instruction counts. If timings are incomplete,
	// weight every instruction equally and show only the chain length.
	scores := make([]int, path.Count)
	prev := make([]int, path.Count)
	end := first
	for i := first; i <= last; i++ {
		parent, best := -1, 0
		for _, in := range inputs[i] {
			if in.From >= first && (parent < 0 || scores[in.From-first] > best) {
				parent, best = in.From, scores[in.From-first]
			}
		}
		weight := 1
		if path.Timed == path.Count {
			weight = perf[i].Latency
		}
		prev[i-first], scores[i-first] = parent, best+weight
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
