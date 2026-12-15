package analysis

import (
	"loov.dev/lensm/internal/disasm"
)

// Dependency connects a register or flag read to the row that supplied it.
type Dependency struct {
	From int
	Name string
	Mask uint64 // bytes supplied by this writer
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
	// Keep each writer while it still supplies at least one byte.
	type writer struct {
		row  int
		mask uint64
	}
	last := map[string][]writer{}
	for i, ix := range insts {
		e := ix.Effects
		if targets[i] || e == nil {
			clear(last)
		}
		if e == nil {
			continue
		}
		for _, name := range e.Reads {
			wanted := e.ReadMask(name)
			for _, w := range last[name] {
				if w.mask&wanted != 0 {
					inputs[i] = append(inputs[i], Dependency{w.row, name, w.mask & wanted})
				}
			}
		}
		for _, name := range e.Undefined {
			delete(last, name)
		}
		for _, name := range e.Writes {
			written := e.WriteMask(name)
			keep := last[name][:0]
			for _, w := range last[name] {
				w.mask &^= written
				if w.mask != 0 {
					keep = append(keep, w)
				}
			}
			last[name] = append(keep, writer{i, written})
		}
		// Call also links data symbols in the listing.
		if e.Flow != "" {
			clear(last)
		}
	}
	return inputs
}
