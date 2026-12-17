package analysis

import (
	"loov.dev/lensm/internal/disasm"
)

// Dependency connects a register, flag or stack read to the row that supplied it.
type Dependency struct {
	From     int
	Register disasm.Register // NoRegister for a stack input
	Mask     disasm.ByteMask // bytes supplied by this writer
}

// Dependencies returns the known inputs of each row within its basic
// block. Stop at joins, calls and unknown instructions. Track memory only for
// exact fixed stack slots with no intervening possible alias.
func Dependencies(insts []disasm.Inst) [][]Dependency {
	return buildGraph(insts).inputs
}

type dependencyGraph struct {
	inputs  [][]Dependency
	targets []bool
}

func buildGraph(insts []disasm.Inst) dependencyGraph {
	inputs := make([][]Dependency, len(insts))
	targets := make([]bool, len(insts))
	for i, ix := range insts {
		if j := i + ix.RefOffset; ix.RefOffset != 0 && j >= 0 && j < len(insts) {
			targets[j] = true
		}
	}
	var last writers
	for i, ix := range insts {
		e := ix.Effects
		if targets[i] || e == nil {
			last.reset()
		}
		if e == nil {
			continue
		}
		inputs[i] = last.step(e, i, nil)
		// Call also links data symbols in the listing.
		if e.Flow != "" {
			last.reset()
		}
	}
	return dependencyGraph{inputs, targets}
}

type slot struct {
	start, size int64
	row         int
}

func stackPointer(r disasm.Register) bool {
	return r == disasm.RSP || r == disasm.ESP || r == disasm.SP
}

func stackAccess(e *disasm.Effects) (int64, int64) {
	a := e.Address
	if a == nil || !stackPointer(a.Base) || a.Index != disasm.NoRegister || a.Segment != disasm.NoRegister || a.Writeback || e.X86.ShortAddress || e.Partial != "" || e.Flow != "" {
		return 0, 0
	}
	for _, op := range e.Operands {
		if op.Kind == disasm.OperandMemory && op.Bits > 0 && op.Bits <= 512 && op.Bits%8 == 0 && op.Write == e.Store && op.Read == e.Load {
			return a.Disp, int64(op.Bits / 8)
		}
	}
	return 0, 0
}

// Record each byte so a narrower overwrite breaks an earlier wide store.
type stackBytes map[int64]slot

func (stack stackBytes) track(e *disasm.Effects, row int, inputs []Dependency) []Dependency {
	off, size := stackAccess(e)
	if size == 0 {
		if e.Store {
			clear(stack)
		}
		return inputs
	}
	prev := stack[off]
	intact := row >= 0 && e.Load && prev.start == off && prev.size == size
	for j := range size {
		intact = intact && stack[off+j] == prev
		if e.Store {
			stack[off+j] = slot{off, size, row}
		}
	}
	if intact {
		inputs = append(inputs, Dependency{prev.row, disasm.NoRegister, disasm.ByteMask(1)<<size - 1})
	}
	return inputs
}

// Keep each writer while it still supplies at least one byte.
type writer struct {
	row  int
	mask disasm.ByteMask
}

type writers struct {
	stack stackBytes
	// Reset membership at block boundaries but reuse the writer slices.
	live disasm.RegisterSet
	last [disasm.RegisterCount][]writer
}

func (w *writers) reset() {
	w.live = disasm.RegisterSet{}
	clear(w.stack)
}

// A negative row seeds the state with writes from the previous pass.
func (w *writers) step(e *disasm.Effects, row int, inputs []Dependency) []Dependency {
	if e.Store || e.Load {
		if e.Store && w.stack == nil {
			w.stack = make(stackBytes)
		}
		inputs = w.stack.track(e, row, inputs)
	}
	if row >= 0 {
		inputs = w.inputs(e, inputs)
	}
	w.write(e, row)
	return inputs
}

func (w *writers) inputs(e *disasm.Effects, inputs []Dependency) []Dependency {
	for reg := range e.ReadRegisters {
		if !w.live.Has(reg) {
			continue
		}
		wanted := e.ReadMask(reg)
		for _, prev := range w.last[reg] {
			if prev.mask&wanted != 0 {
				inputs = append(inputs, Dependency{prev.row, reg, prev.mask & wanted})
			}
		}
	}

	return inputs
}

func (w *writers) write(e *disasm.Effects, row int) {
	for reg := range e.Undefined.All {
		w.live.Remove(reg)
	}
	for reg := range e.Writes.All {
		if stackPointer(reg) {
			clear(w.stack)
		}
		written := e.WriteMask(reg)
		keep := w.last[reg][:0]
		if written != disasm.AllBytes && w.live.Has(reg) {
			for _, prev := range w.last[reg] {
				prev.mask &^= written
				if prev.mask != 0 {
					keep = append(keep, prev)
				}
			}
		}
		w.live.Add(reg)
		w.last[reg] = append(keep, writer{row, written})
	}
}
