package analysis

import (
	"slices"
	"strconv"
	"strings"
)

// Timing is the input that determines a result's earliest ready time.
// Start and Ready are cycles when every latency is known, steps otherwise.
type Timing struct {
	Number          int // one-based instruction number, zero for visual spacers
	Start, Ready    int
	Dependency      // From is -1 when the input is available at entry.
	Critical        bool
	upper, fallback bool
}

// CriticalPath covers one basic block or a single pass through a linear loop.
type CriticalPath struct {
	First           int // index of the first instruction in the listing
	Truncated       bool
	Loop            bool // assume the loop continues across block boundaries
	Upper, Fallback bool
	Incomplete      string // first instruction with missing or partial effects
	Rows            []int
	Timeline        []Timing       // indexed by listing row minus First
	Inputs          [][]Dependency // same indices as Timeline
	Cycles          int
	Count           int
	Timed           int
	Ports           int
	Pressure        float64
	Group           string
}

func (f *Function) pathInputs(first, last int) (inputs [][]Dependency, loop bool) {
	insts := f.code.Insts
	graph := f.dependencies()
	limit := last
	for i := first; i <= last; i++ {
		e := insts[i].Effects
		if (i > first && graph.targets[i]) || (e == nil && insts[i].Text == "") {
			limit = i - 1
			break
		}
		if e != nil && e.Flow != "" {
			limit = i
			break
		}
	}
	if limit == last {
		return graph.inputs[first : last+1], false
	}
	span, ok := f.LoopAt(first)
	if !ok || limit+1 >= span.To || !f.LoopStats(f.cpu, span).Linear {
		return graph.inputs[first : limit+1], false
	}

	// On the continuing path, carry writes across joins and untaken exits.
	// Leave the cached block graph intact for other selections.
	limit = min(last, span.To-1)
	inputs = make([][]Dependency, limit-first+1)
	var w writers
	for i := span.From; i <= limit; i++ {
		if e := insts[i].Effects; e != nil {
			in := w.step(e, i, nil)
			if i >= first {
				inputs[i-first] = in
			}
		}
	}
	return inputs, true
}

func (f *Function) estimate(perf []Measurement, first, last int) CriticalPath {
	insts := f.code.Insts
	var path CriticalPath
	if first < 0 || last >= len(insts) || last < first {
		return path
	}
	path.First = first
	path.Inputs, path.Loop = f.pathInputs(first, last)
	path.Truncated = len(path.Inputs) < last-first+1
	groups := map[string]int{}
	for j := range path.Inputs {
		i := first + j
		e := insts[i].Effects
		if e == nil && insts[i].Text == "" {
			continue
		}
		if e == nil || e.Partial != "" {
			return CriticalPath{First: first, Incomplete: insts[i].Text}
		}
		path.Count++
		p := perf[i]
		if p.Known {
			if p.HasLatency {
				path.Timed++
			}
			if addPorts(groups, p.Ports) {
				path.Ports++
			}
		}
	}
	if path.Count == 0 {
		return path
	}
	path.Pressure, path.Group = portPressure(groups)
	// Never mix cycles and instruction counts. If timings are incomplete,
	// weight every instruction equally and show only the chain length.
	path.Timeline = make([]Timing, len(path.Inputs))
	end := first
	number := 0
	for j := range path.Timeline {
		i := first + j
		if insts[i].Effects == nil {
			continue
		}
		row := &path.Timeline[j]
		number++
		row.Number = number
		row.From = -1
		best := 1
		timed := path.Timed == path.Count
		if timed {
			best = perf[i].Latency
			row.upper = perf[i].Upper
		}
		// Inputs ready at entry can still dominate a shorter chain.
		for _, in := range path.Inputs[j] {
			if in.From < first {
				continue
			}
			cost, upper, exact := 1, false, true
			if timed {
				cost, upper, exact = perf[i].InputLatency(insts[i].Effects, in.Register, in.Mask)
			}
			start := path.Timeline[in.From-first].Ready
			if score := start + cost; score > best || score == best && row.From < 0 {
				row.Start, row.Dependency = start, in
				row.upper, row.fallback = upper, !exact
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
		row := &path.Timeline[i-first]
		row.Critical = true
		path.Upper = path.Upper || row.upper
		path.Fallback = path.Fallback || row.fallback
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
