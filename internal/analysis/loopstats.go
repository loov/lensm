package analysis

import (
	"slices"

	"loov.dev/lensm/internal/disasm"
)

func LoopStatsFor(insts []disasm.Inst, row disasm.LineRange) LoopStats {
	stats := inspectLoop(insts[row.From:row.To])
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
	Instructions, Bytes, Known, Branches, Loads, Stores int
	Marks                                               [len(disasm.Marks)]int
	Carried                                             []string
	Linear, BoundsExit                                  bool
}

// A register used before its first definition can take its value from
// the previous iteration. Only infer this on a single path around the loop.
func inspectLoop(body []disasm.Inst) LoopStats {
	st := LoopStats{Linear: true}
	live := map[string]uint64{}
	defined := map[string]uint64{}
	invalid := map[string]bool{}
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
		for _, reg := range e.Reads {
			if !invalid[reg] {
				live[reg] |= e.ReadMask(reg) &^ defined[reg]
			}
		}
		for _, reg := range e.Writes {
			defined[reg] |= e.WriteMask(reg)
			delete(invalid, reg)
		}
		for _, reg := range e.Undefined {
			invalid[reg] = true
			delete(defined, reg)
		}
	}
	if st.Linear {
		for reg := range live {
			if live[reg]&defined[reg] != 0 {
				st.Carried = append(st.Carried, reg)
			}
		}
		slices.Sort(st.Carried)
	}
	return st
}
