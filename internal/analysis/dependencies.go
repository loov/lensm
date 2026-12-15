package analysis

import (
	"loov.dev/lensm/internal/disasm"
)

// Dependency connects a register or flag read to the row that supplied it.
type Dependency struct {
	From     int
	Register disasm.Register
	Mask     disasm.ByteMask // bytes supplied by this writer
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
		mask disasm.ByteMask
	}
	// Reset membership at block boundaries but reuse the writer slices.
	var live disasm.RegisterSet
	var last [disasm.RegisterCount][]writer
	for i, ix := range insts {
		e := ix.Effects
		if targets[i] || e == nil {
			live = disasm.RegisterSet{}
		}
		if e == nil {
			continue
		}
		for reg := range e.ReadRegisters {
			if !live.Has(reg) {
				continue
			}
			wanted := e.ReadMask(reg)
			for _, w := range last[reg] {
				if w.mask&wanted != 0 {
					inputs[i] = append(inputs[i], Dependency{w.row, reg, w.mask & wanted})
				}
			}
		}
		for reg := range e.Undefined.All {
			live.Remove(reg)
		}
		for reg := range e.Writes.All {
			written := e.WriteMask(reg)
			keep := last[reg][:0]
			if written != disasm.AllBytes && live.Has(reg) {
				for _, w := range last[reg] {
					w.mask &^= written
					if w.mask != 0 {
						keep = append(keep, w)
					}
				}
			}
			live.Add(reg)
			last[reg] = append(keep, writer{i, written})
		}
		// Call also links data symbols in the listing.
		if e.Flow != "" {
			live = disasm.RegisterSet{}
		}
	}
	return inputs
}
