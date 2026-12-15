package codeview

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Analyze only a selected run in one block. The path uses operand-form
// latency, which can overstate the latency of a particular input.
type criticalPath struct {
	rows                []int
	cycles              int
	count, timed, ports int
	pressure            float64
	group               string
}

func (p criticalPath) chain() (title, value string) {
	if p.count == 0 {
		return "Critical path", "Select instructions in one basic block"
	}
	if p.timed == p.count {
		return "Critical path", fmt.Sprintf("≈%d cycles · %d instructions", p.cycles, len(p.rows))
	}
	return "Longest chain", fmt.Sprintf("%d of %d instructions · %d/%d latencies", len(p.rows), p.count, p.timed, p.count)
}

func (p criticalPath) portDemand() string {
	if p.group == "" {
		return ""
	}
	text := fmt.Sprintf("%.2f cycles on %s", p.pressure, p.group)
	if p.ports != p.count {
		text += fmt.Sprintf(" (%d/%d)", p.ports, p.count)
	}
	return text
}

func (p criticalPath) label() string {
	title, text := p.chain()
	if p.count > 0 {
		text = title + "  " + text
	}
	if demand := p.portDemand(); demand != "" {
		text += "     Port demand  " + demand
	}
	return text
}

func estimate(insts []disasm.Inst, inputs [][]disasm.Dependency, perf []instPerf, first, last int) criticalPath {
	var path criticalPath
	if first < 0 || last >= len(insts) || last < first {
		return path
	}
	path.count = last - first + 1
	groups := map[string]int{}
	for i := first; i <= last; i++ {
		e := insts[i].Effects
		if e == nil || i < last && e.Flow != "" {
			return criticalPath{}
		}
		p := perf[i]
		if !p.ok {
			continue
		}
		if p.Latency > 0 {
			path.timed++
		}
		if addPorts(groups, p.Ports) {
			path.ports++
		}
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
		if demand > path.pressure || demand == path.pressure && group < path.group {
			path.pressure, path.group = demand, group
		}
	}
	// Never mix cycles and instruction counts. If timings are incomplete,
	// weight every instruction equally and show only the chain length.
	scores := make([]int, path.count)
	prev := make([]int, path.count)
	end := first
	for i := first; i <= last; i++ {
		parent, best := -1, 0
		for _, in := range inputs[i] {
			if in.From >= first && scores[in.From-first] > best {
				parent, best = in.From, scores[in.From-first]
			}
		}
		weight := 1
		if path.timed == path.count {
			weight = perf[i].Latency
		}
		prev[i-first], scores[i-first] = parent, best+weight
		if scores[i-first] > scores[end-first] {
			end = i
		}
	}
	if path.timed == path.count {
		path.cycles = scores[end-first]
	}
	for i := end; i >= first; i = prev[i-first] {
		path.rows = append(path.rows, i)
	}
	slices.Reverse(path.rows)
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
