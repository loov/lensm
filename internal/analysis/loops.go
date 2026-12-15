package analysis

import (
	"slices"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Loops returns half-open listing spans for backward branches on a
// cycle. Several branches to one target share the longest span. Spans
// can nest or include cold code, so these are approximate loop bodies.
func Loops(insts []disasm.Inst) []disasm.LineRange {
	target := func(i int) int {
		ix := &insts[i]
		if ix.Effects == nil || ix.Effects.Flow != disasm.FlowBranch && ix.Effects.Flow != disasm.FlowJump {
			return -1
		}
		if ix.RefOffset == 0 && (ix.RefPC == 0 || ix.RefPC != ix.PC) {
			return -1
		}
		return i + ix.RefOffset
	}

	// A backward edge inside an outer loop can lead to a shared exit.
	// Require a path from the proposed header to the closing instruction
	// that stays inside the loop. Reuse the work list across candidates.
	seen := make([]int, len(insts))
	var stack []int
	generation := 0
	visit := func(start, end int) {
		generation++
		stack = append(stack[:0], start)
		for len(stack) > 0 {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if i < start || i >= end || seen[i] == generation {
				continue
			}
			seen[i] = generation
			ix := &insts[i]
			if j := target(i); j >= 0 {
				stack = append(stack, j)
			}
			// The Go stack growth path restarts the function.
			if strings.HasPrefix(ix.Call, "runtime.morestack") || ix.Effects != nil && (ix.Effects.Flow == disasm.FlowReturn || ix.Effects.Flow == disasm.FlowJump) {
				continue
			}
			stack = append(stack, i+1)
		}
	}
	visit(0, len(insts))
	ends := make(map[int][]int)
	for i := range insts {
		if j := target(i); j >= 0 && j <= i && seen[i] != 0 {
			ends[j] = append(ends[j], i)
		}
	}
	// Work from right to left so a compiler can lay out an inner
	// loop after the outer branch. Include each nested loop in full.
	spans := []disasm.LineRange{}
	var nested []disasm.LineRange
	for i := len(insts) - 1; i >= 0; i-- {
		candidates := ends[i]
		if len(candidates) == 0 {
			continue
		}
		for _, last := range slices.Backward(candidates) {
			end := last + 1
			n := len(nested)
			for n > 0 && nested[n-1].From < end {
				n--
				end = max(end, nested[n].To)
			}
			visit(i, end)
			if seen[last] != generation {
				continue
			}
			span := disasm.LineRange{From: i, To: end}
			spans = append(spans, span)
			nested = append(nested[:n], span)
			break
		}
	}
	slices.Reverse(spans)
	return spans
}

func (f *Function) Loops() []disasm.LineRange {
	if f.loops == nil {
		f.loops = Loops(f.code.Insts)
	}
	return f.loops
}

// LoopAt returns the innermost loop at row. Build the hover index on demand.
func (f *Function) LoopAt(row int) (disasm.LineRange, bool) {
	spans := f.Loops()
	if len(spans) == 0 || row < 0 || row >= len(f.code.Insts) {
		return disasm.LineRange{}, false
	}
	if f.loopRows == nil {
		f.loopRows = make([]int, len(f.code.Insts))
		var stack []int
		next := 0
		for i := range f.loopRows {
			for len(stack) > 0 && spans[stack[len(stack)-1]].To <= i {
				stack = stack[:len(stack)-1]
			}
			if next < len(spans) && spans[next].From == i {
				stack = append(stack, next)
				next++
			}
			if len(stack) > 0 {
				f.loopRows[i] = stack[len(stack)-1] + 1
			}
		}
	}
	if i := f.loopRows[row]; i != 0 {
		return spans[i-1], true
	}
	return disasm.LineRange{}, false
}
