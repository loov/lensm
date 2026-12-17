package analysis

import (
	"slices"

	"loov.dev/lensm/internal/disasm"
)

func LoopStatsFor(insts []disasm.Inst, row disasm.LineRange) LoopStats {
	return loopStatsFor(insts, row, nil)
}

// LoopStats returns read-only results for this loop and CPU.
func (f *Function) LoopStats(cpu string, span disasm.LineRange) LoopStats {
	costs := f.Costs(cpu)
	if stats, ok := f.loopStats[span]; ok {
		return stats
	}
	if f.loopStats == nil {
		f.loopStats = make(map[disasm.LineRange]LoopStats)
	}
	stats := loopStatsFor(f.code.Insts, span, costs[span.From:span.To])
	f.loopStats[span] = stats
	return stats
}

func loopStatsFor(insts []disasm.Inst, row disasm.LineRange, costs []Measurement) LoopStats {
	stats := inspectLoop(insts[row.From:row.To], costs)
	// The repeat branch can fall straight into the bounds failure.
	if e := insts[row.To-1].Effects; e != nil && e.Flow == disasm.FlowBranch && insts[row.To-1].Marks&disasm.MarkBoundsCheck == 0 {
		for _, next := range insts[row.To:] {
			if next.Text != "" {
				if next.Marks&disasm.MarkBoundsCheck != 0 {
					stats.BoundsExit = true
				}
				break
			}
		}
	}
	return stats
}

type LoopStats struct {
	Throughput         LoopThroughput
	Instructions       int
	Bytes              int
	Known              int
	Branches           int
	Loads, Stores      int
	Marks              [len(disasm.Marks)]int
	Carried            []LoopValue
	Linear, BoundsExit bool
}

// A register used before its first definition can take its value from
// the previous iteration. Only infer this on a single path around the loop.
func inspectLoop(body []disasm.Inst, costs []Measurement) LoopStats {
	st := LoopStats{Linear: true}
	for i, ix := range body {
		if ix.Text == "" {
			continue
		}
		st.Instructions++
		st.Bytes += ix.Size
		for k, m := range disasm.Marks {
			// Count the guard in the loop, even if its panic call is outside.
			if ix.Marks&m != 0 && (m != disasm.MarkBoundsCheck || ix.Call == "") {
				st.Marks[k]++
			}
		}
		e := ix.Effects
		if e == nil {
			st.Linear = false
			continue
		}
		if e.Partial == "" {
			st.Known++
		} else {
			st.Linear = false
		}
		if e.Load {
			st.Loads++
		}
		if e.Store {
			st.Stores++
		}
		switch e.Flow {
		case disasm.FlowJump, disasm.FlowBranch:
			st.Branches++
			target := i + ix.RefOffset
			if i < len(body)-1 && (e.Flow == disasm.FlowJump || target >= 0 && target < len(body)) {
				st.Linear = false
			}
		case disasm.FlowCall, disasm.FlowReturn:
			st.Linear = false
		}
	}
	if st.Linear {
		st.Carried, st.Throughput = loopLinks(body, costs)
	}
	return st
}

func loopLinks(body []disasm.Inst, costs []Measurement) ([]LoopValue, LoopThroughput) {
	var timing LoopThroughput
	var edges []loopEdge
	last := registerWriters{}
	// Negative positions distinguish previous-pass writers.
	for i, ix := range body {
		if ix.Text != "" {
			last.write(ix.Effects, i-len(body), nil)
		}
	}
	var values []LoopValue
	var inputs []Dependency
	for i, ix := range body {
		if ix.Text == "" {
			continue
		}
		inputs = last.inputs(ix.Effects, inputs[:0])
		for _, in := range inputs {
			if costs != nil {
				p := costs[i]
				if p.Known && p.HasLatency {
					cycles, upper, exact := p.InputLatency(ix.Effects, in.Register, in.Mask)
					edges = append(edges, loopEdge{in.From, i, cycles, in.Register, upper || !exact})
				} else if !ix.Effects.Writes.Empty() {
					timing.Incomplete = true
				}
			}
			if in.From < 0 {
				values = addLoopRead(values, len(body)+in.From, i, in)
			}
		}
		last.write(ix.Effects, i, nil)
	}
	if costs != nil {
		timing.estimate(body, costs, edges)
	}
	describeLoopValues(body, values, edges)
	// Independent accumulators often share the same limiting rate.
	extra := false
	for _, v := range values {
		if float64(v.Cycles) == timing.Recurrence && v.Approximate {
			timing.Approximate = true
		}
		if v.Limiting(timing) && (v.Writer != timing.Writer || v.Register != timing.Register) {
			extra = true
			timing.LimitingRows = append(timing.LimitingRows, v.Path...)
		}
	}
	if extra {
		slices.Sort(timing.LimitingRows)
		timing.LimitingRows = slices.Compact(timing.LimitingRows)
	}
	return values, timing
}
