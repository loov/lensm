package analysis

import (
	"math"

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
	Writer                  int // relative to the start of the loop
	Incomplete, Approximate bool
}

func (t LoopThroughput) Cycles() float64 { return max(t.Pressure, t.Issue, t.Recurrence) }

func (t *LoopThroughput) estimate(body []disasm.Inst, costs []Measurement, edges []loopEdge) {
	groups := map[string]int{}
	forms := map[string]float64{}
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
			}
		} else if !ports && (m.NoUops || m.Uops != 0) {
			t.Incomplete = true
		}
	}
	t.Pressure, t.Group = portPressure(groups)
	t.recurrence(len(body), edges)
}

type loopEdge struct {
	from, to int // negative from refers to the previous pass
	latency  int
	reg      disasm.Register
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
	if n > 256 {
		t.Incomplete = true
		return
	}
	history := make([]int, (n+1)*n)
	prev, next := make([]int, rows), make([]int, rows)
	for k := 1; k <= n; k++ {
		for i := range next {
			next[i] = -1
		}
		for _, e := range edges {
			var score int
			if e.from < 0 {
				score = prev[rows+e.from]
			} else {
				score = next[e.from]
			}
			if score >= 0 {
				next[e.to] = max(next[e.to], score+e.latency)
			}
		}
		for j, e := range carried {
			history[k*n+j] = next[rows+e.from]
		}
		prev, next = next, prev
	}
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
			t.Recurrence, t.Register, t.Writer = rate, e.reg, rows+e.from
		}
	}
}
