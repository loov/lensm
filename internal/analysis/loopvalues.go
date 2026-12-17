package analysis

import (
	"slices"

	"loov.dev/lensm/internal/disasm"
)

type LoopRole string

const (
	LoopAccumulator LoopRole = "Accumulator"
	LoopFlags       LoopRole = "Flags"
	LoopLoad        LoopRole = "Loaded value"
	LoopIndex       LoopRole = "Index"
	LoopCounter     LoopRole = "Counter"
)

// LoopValue groups reads of a register or fixed stack slot on the next pass.
// All row numbers are relative to the loop header.
type LoopValue struct {
	Register    disasm.Register
	Writer      int
	Reads       []LoopRead
	Role        LoopRole
	Path        []int // timed path from the previous value back to this writer
	Cycles      int
	Approximate bool
}

type LoopRead struct {
	Row  int
	Mask disasm.ByteMask
}

func addLoopRead(values []LoopValue, writer, reader int, in Dependency) []LoopValue {
	for i, v := range values {
		if v.Register == in.Register && v.Writer == writer {
			values[i].Reads = append(v.Reads, LoopRead{reader, in.Mask})
			return values
		}
	}
	return append(values, LoopValue{Register: in.Register, Writer: writer, Reads: []LoopRead{{reader, in.Mask}}})
}

func (v LoopValue) role(body []disasm.Inst) LoopRole {
	if v.Register == disasm.NoRegister {
		return ""
	}
	if v.Register.IsFlag() {
		return LoopFlags
	}
	ix := body[v.Writer]
	e := ix.Effects
	if e.Load && (ix.Operation() == disasm.OpMove || ix.Mnemonic == "MOVSD_XMM" || ix.Mnemonic == "MOVSS") && !e.Reads.Has(v.Register) {
		return LoopLoad
	}
	if !slices.ContainsFunc(v.Reads, func(r LoopRead) bool { return r.Row == v.Writer }) {
		return ""
	}
	a := e.Operands
	if len(a) == 0 || a[0].Register != v.Register {
		return ""
	}
	step := ix.Mnemonic == "INC" || ix.Mnemonic == "DEC" ||
		(ix.Operation() == disasm.OpAdd || ix.Operation() == disasm.OpSubtract) && a[len(a)-1].Kind == disasm.OperandImmediate
	for _, r := range v.Reads {
		addr := body[r.Row].Effects.Address
		if addr != nil && (addr.Index == v.Register || addr.Base == v.Register) {
			if step {
				return LoopIndex
			}
			return ""
		}
	}
	if step {
		return LoopCounter
	}
	if !singleInput(a, v.Register, v.Dependency(0).Mask) {
		return ""
	}
	switch ix.Mnemonic {
	case "FMADD", "MADD":
		if len(a) == 4 && a[3].Register == v.Register {
			return LoopAccumulator
		}
	case "FMLA", "MLA", "ADD", "ADDS", "FADD", "ADDSS", "ADDSD", "ADDPS", "ADDPD", "VADDSS", "VADDSD", "VADDPS", "VADDPD":
		return LoopAccumulator
	}
	return ""
}

// Isolate each one-pass recurrence. A value used on the next pass
// need not feed back into its own writer (for example a preload).
func describeLoopValues(body []disasm.Inst, values []LoopValue, edges []loopEdge) {
	var scores, via []int
	if len(edges) > 0 && len(values) <= maxCarried {
		scores = make([]int, len(body))
		via = make([]int, len(body))
	}
	for i := range values {
		v := &values[i]
		v.Role = v.role(body)
		if scores == nil {
			continue
		}
		advanceLoop(edges, scores, via, func(e loopEdge) int {
			if len(body)+e.from == v.Writer && e.reg == v.Register {
				return 0
			}
			return -1
		})
		if scores[v.Writer] < 0 {
			continue
		}
		v.Cycles = scores[v.Writer]
		for row := v.Writer; row >= 0; {
			v.Path = append(v.Path, row)
			e := edges[via[row]]
			v.Approximate = v.Approximate || e.approximate
			row = e.from
		}
		slices.Reverse(v.Path)
	}
}

// Limiting reports whether this value completes a one-pass cycle tied
// for the largest throughput constraint.
func (v LoopValue) Limiting(t LoopThroughput) bool {
	return v.Cycles > 0 && float64(v.Cycles) == t.Cycles() && t.Recurrence == t.Cycles()
}

// Dependency identifies the bytes the next pass reads from this writer.
func (v LoopValue) Dependency(header int) Dependency {
	d := Dependency{From: header + v.Writer, Register: v.Register}
	for _, r := range v.Reads {
		d.Mask |= r.Mask
	}
	return d
}
