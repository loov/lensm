package analysis

import (
	"loov.dev/lensm/internal/disasm"
)

// Dependency connects a register or flag read to the row that supplied it.
type Dependency struct {
	From int
	Name string
}

// Dependencies returns the known inputs of each row within its basic
// block. Stop at joins, calls and unknown instructions. The registers
// used for addresses are tracked, but memory aliasing is not modeled.
func Dependencies(insts []disasm.Inst) [][]Dependency {
	inputs := make([][]Dependency, len(insts))
	targets := make([]bool, len(insts))
	for i, ix := range insts {
		if j := i + ix.RefOffset; ix.RefOffset != 0 && j >= 0 && j < len(insts) {
			targets[j] = true
		}
	}
	last := map[string]int{}
	for i, ix := range insts {
		e := ix.Effects
		if targets[i] || e == nil {
			clear(last)
		}
		if e == nil {
			continue
		}
		for _, name := range e.Reads {
			if from, ok := last[name]; ok {
				inputs[i] = append(inputs[i], Dependency{from, name})
			}
		}
		for _, name := range e.Undefined {
			delete(last, name)
		}
		for _, name := range e.Writes {
			last[name] = i
		}
		// Call also links data symbols in the listing.
		if e.Flow != "" {
			clear(last)
		}
	}
	return inputs
}
