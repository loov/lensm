package analysis

import (
	"math"
	"slices"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// LoopThroughput estimates cycles per steady-state pass. Independent
// constraints overlap, so the largest estimate sets the pace.
type LoopThroughput struct {
	CPU                     string
	Group                   string
	Form                    string
	Pressure                float64
	Issue                   float64
	Recurrence              float64
	Register                disasm.Register
	Writer                  int   // relative to the start of the loop
	LimitingRows            []int // relative to the start of the loop
	Incomplete, Approximate bool
}

func (t LoopThroughput) Cycles() float64 { return max(t.Pressure, t.Issue, t.Recurrence) }

func (t *LoopThroughput) estimate(body []disasm.Inst, costs []Measurement, edges []loopEdge) {
	groups := map[string]int{}
	forms := map[string]float64{}
	var busiest string
	for i, ix := range body {
		if ix.Text == "" {
			continue
		}
		m := costs[i]
		if !m.Known {
			t.Incomplete = true
			continue
		}
		t.CPU = m.Arch
		ports := addPorts(groups, m.Ports)
		// An isolated branch benchmark does not model this loop's taken pattern.
		if ix.Effects.Flow == "" && !m.NoTP && m.TP > 0 {
			forms[m.Form] += m.TP
			if forms[m.Form] > t.Issue {
				t.Issue, t.Form = forms[m.Form], ix.Mnemonic
				busiest = m.Form
			}
		} else if !ports && (m.NoUops || m.Uops != 0) {
			t.Incomplete = true
		}
	}
	t.Pressure, t.Group = portPressure(groups)
	t.recurrence(len(body), edges)
	if t.Cycles() == 0 || t.Recurrence == t.Cycles() {
		return
	}
	for i, ix := range body {
		m := costs[i]
		if ix.Text == "" || !m.Known {
			continue
		}
		if t.Pressure == t.Cycles() {
			clear(groups)
			if !addPorts(groups, m.Ports) {
				continue
			}
			for ports := range groups {
				if strings.Trim(ports, t.Group) == "" {
					t.LimitingRows = append(t.LimitingRows, i)
					break
				}
			}
		} else if ix.Effects.Flow == "" && !m.NoTP && m.TP > 0 && m.Form == busiest {
			t.LimitingRows = append(t.LimitingRows, i)
		}
	}
}

type loopEdge struct {
	from, to    int // negative from refers to the previous pass
	latency     int
	reg         disasm.Register
	approximate bool
}

const maxCarried = 256

// Follow previous-pass edges and then the forward edges in reader order.
// A negative score means the instruction is unreachable from these inputs.
func advanceLoop(edges []loopEdge, scores, via []int, previous func(loopEdge) int) {
	for i := range scores {
		scores[i] = -1
	}
	for j, e := range edges {
		var score int
		if e.from < 0 {
			score = previous(e)
		} else {
			score = scores[e.from]
		}
		if score >= 0 && score+e.latency > scores[e.to] {
			scores[e.to] = score + e.latency
			via[e.to] = j
		}
	}
}

// Karp's maximum cycle mean on the carried writes. One step follows
// a previous-pass edge, then any number of forward edges. This counts
// the passes around a cycle, including cycles spanning multiple passes.
func (t *LoopThroughput) recurrence(rows int, edges []loopEdge) {
	var carried []loopEdge
	seen := make([]bool, rows)
	for _, e := range edges {
		if e.from < 0 && !seen[rows+e.from] {
			seen[rows+e.from] = true
			carried = append(carried, e)
		}
	}
	n := len(carried)
	if n == 0 {
		return
	}
	// Avoid quadratic scratch space for unusually large generated loops.
	if n > maxCarried {
		t.Incomplete = true
		return
	}
	history := make([]int, (n+1)*n)
	prev, next := make([]int, rows), make([]int, rows)
	via := make([]int, rows)
	// Replay a pass from its carried scores to recover the actual edges
	// without storing a predecessor for every row of every pass.
	step := func(k int) {
		for j, e := range carried {
			prev[rows+e.from] = history[(k-1)*n+j]
		}
		advanceLoop(edges, next, via, func(e loopEdge) int { return prev[rows+e.from] })
	}
	for k := 1; k <= n; k++ {
		step(k)
		for j, e := range carried {
			history[k*n+j] = next[rows+e.from]
		}
	}
	endRow := -1
	for j, e := range carried {
		end := history[n*n+j]
		if end < 0 {
			continue
		}
		rate := math.Inf(1)
		for k := range n {
			if score := history[k*n+j]; score >= 0 {
				rate = min(rate, float64(end-score)/float64(n-k))
			}
		}
		if rate > t.Recurrence {
			t.Recurrence, endRow = rate, rows+e.from
		}
	}
	if endRow < 0 {
		return
	}

	// The maximizing walk may end downstream of the limiting cycle.
	// Only the segment between two visits to a carried writer repeats.
	var path []int
	lastApproximate := -1
	visited := map[int]int{}
	for k := n; k >= 0; k-- {
		if start, ok := visited[endRow]; ok {
			t.Approximate = lastApproximate >= start
			if t.Recurrence == t.Cycles() {
				t.LimitingRows = path[start:]
				slices.Sort(t.LimitingRows)
				t.LimitingRows = slices.Compact(t.LimitingRows)
			}
			return
		}
		visited[endRow] = len(path)
		if k == 0 {
			break
		}
		step(k)
		for {
			path = append(path, endRow)
			e := edges[via[endRow]]
			if e.approximate {
				lastApproximate = len(path) - 1
			}
			if e.from < 0 {
				endRow = rows + e.from
				t.Writer, t.Register = endRow, e.reg
				break
			}
			endRow = e.from
		}
	}
}
