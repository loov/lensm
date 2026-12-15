package cpucost

import (
	"fmt"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

// Selected M1 performance-core measurements, grouped by matching forms.
// Sources and assumptions are in internal/asmref/README.md. Rates are
// reciprocal throughput in cycles per instruction, not instructions/cycle.
const Firestorm = "Apple M1 Firestorm"

func firestormTiming(cycles int, tp float64) Perf {
	return Perf{HasLatency: true, Latency: cycles, TP: tp, Uops: 1}
}

func firestorm(ix disasm.Inst) (Perf, bool) {
	e := ix.Effects
	if e == nil || e.Partial != "" {
		return Perf{}, false
	}
	op := ix.Mnemonic
	a := e.Operands
	var c Perf
	form := op
	switch {
	case op == "NOP":
		c = Perf{TP: 0.125, Uops: 1}
	case e.Flow == disasm.FlowBranch:
		// Taken and not-taken rates differ. The static instruction gives no mix.
		c = Perf{Uops: 1}
	case op == "B" || op == "BL":
		c = Perf{TP: 1, Uops: 1}
	case len(a) == 0:
		return Perf{}, false
	case op == "LDR" && e.Load && e.Address == nil && len(a) == 2 && a[0].Register < disasm.V0 && a[1].Kind == disasm.OperandMemory:
		form = "LDR (literal)"
		c = Perf{TP: 0.333, Uops: 1}
	case e.Load || e.Store:
		if e.Address == nil || len(a) < 2 {
			return Perf{}, false
		}
		c = firestormMemory(op, e)
		if a[0].RegisterCount > 0 {
			form = fmt.Sprintf("%s (%d × %d-bit)", op, a[0].RegisterCount, a[0].Bits)
		} else {
			kind := "offset"
			if e.Address.Index != disasm.NoRegister {
				kind = "indexed"
			}
			if e.Address.Writeback {
				kind = "writeback"
			}
			if a[0].Register >= disasm.V0 {
				kind = "FP/SIMD " + kind
			}
			form = fmt.Sprintf("%s (%d-bit %s)", op, a[0].Bits, kind)
		}
	case a[0].Register >= disasm.V0 || op == "FMOV":
		c = firestormSIMD(op, a)
		if a[0].LaneBits != 0 {
			form = fmt.Sprintf("%s (%d × %d-bit lanes)", op, a[0].Bits/int(a[0].LaneBits), a[0].LaneBits)
		} else {
			form = fmt.Sprintf("%s (%d-bit)", op, a[0].Bits)
		}
	default:
		last := a[len(a)-1]
		shifted := last.Kind == disasm.OperandRegister && strings.Contains(last.Text, ",")
		c = firestormInteger(op, a, shifted)
		if shifted {
			form += " (shifted or extended)"
		} else if last.Kind == disasm.OperandImmediate {
			form += " (immediate)"
		}
	}
	if c.Uops == 0 {
		return Perf{}, false
	}
	c.Arch, c.Form = Firestorm, form
	c.NoTP = c.TP == 0
	c.HasLatency = c.HasLatency || c.Latency > 0
	return c, true
}

func firestormInteger(op string, a []disasm.Operand, shifted bool) Perf {
	switch op {
	case "ADD", "SUB", "NEG", "AND", "BIC", "ORR", "EOR", "MVN":
		if shifted {
			return firestormTiming(2, 0.333)
		}
		return firestormTiming(1, 0.167)
	case "ADDS", "SUBS", "CMP", "CMN", "TST", "ANDS", "NEGS":
		if shifted {
			return firestormTiming(2, 0.667)
		}
		return firestormTiming(1, 0.333)
	case "ADC", "SBC", "CSEL", "CSET", "CSETM", "CSINC", "CSINV", "CSNEG":
		return firestormTiming(1, 0.333)
	case "LSL", "LSR", "ASR", "ROR", "RBIT", "REV", "CLZ", "UBFX", "UXTB", "UXTH", "SXTW", "MOVK":
		return firestormTiming(1, 0.167)
	case "MUL", "UMULH", "SMULH":
		return firestormTiming(3, 0.5)
	case "MADD", "MSUB":
		return firestormTiming(3, 1)
	case "SDIV", "UDIV":
		latency := 9
		if a[0].Bits == 32 {
			latency = 8
		}
		return Perf{Latency: latency, TP: 2, Uops: 1, Upper: true}
	case "MOV", "MOVZ", "MOVN":
		if len(a) == 2 && a[1].Register == disasm.SP {
			if a[0].Bits == 32 {
				return Perf{TP: 0.167, Uops: 1}
			}
			return Perf{TP: 0.125, Uops: 1}
		}
		if a[len(a)-1].Kind == disasm.OperandImmediate {
			return Perf{TP: 0.125, Uops: 1}
		}
	case "ADR", "ADRP":
		return Perf{TP: 0.5, Uops: 1}
	}
	return Perf{}
}

func firestormSIMD(op string, a []disasm.Operand) Perf {
	dst := a[0]
	width := int(dst.LaneBits)
	if width == 0 {
		width = dst.Bits
	}
	switch op {
	case "MOV":
		if dst.LaneBits != 0 && len(a) == 2 && a[1].LaneBits != 0 {
			if dst.Bits == 128 {
				return firestormTiming(0, 0.125)
			}
			return firestormTiming(2, 0.25)
		}
	case "FMOV":
		if len(a) != 2 || dst.RegisterCount != 0 || a[1].RegisterCount != 0 {
			return Perf{}
		}
		switch {
		case a[1].Kind == disasm.OperandImmediate:
			return Perf{TP: 0.25, Uops: 1}
		case dst.Register < disasm.V0:
			return Perf{Latency: 10, Upper: true, TP: 0.5, Uops: 1}
		case a[1].Register < disasm.V0:
			return Perf{Latency: 10, Upper: true, TP: 0.333, Uops: 1}
		}
		return firestormTiming(2, 0.25)
	case "DUP":
		if len(a) == 2 && a[1].Register < disasm.V0 {
			return Perf{Latency: 12, Upper: true, TP: 0.333, Uops: 2}
		}
		return firestormTiming(2, 0.25)
	case "ADD", "SUB", "ADDP", "AND", "ORR", "EOR", "BIC", "BIT", "BIF", "BSL", "NOT", "CNT", "RBIT",
		"SHL", "SLI", "SRI", "USHR", "SSHR", "EXT", "REV16", "REV32", "REV64", "ZIP1", "ZIP2", "UZP1", "UZP2", "TRN1", "TRN2",
		"CMEQ", "CMGE", "CMGT", "CMHI", "CMHS", "CMLE", "CMLT", "CMTST", "FCMEQ", "FCMGE", "FCMGT",
		"SMAX", "SMIN", "UMAX", "UMIN", "FABS", "FNEG", "FMIN", "FMAX", "FMINNM", "FMAXNM", "AESMC", "AESIMC":
		return firestormTiming(2, 0.25)
	case "ADDV", "UADDLV", "SADDLV", "MUL", "MLA", "MLS", "PMULL", "PMULL2", "FADD", "FSUB", "FADDP", "AESE", "AESD":
		return firestormTiming(3, 0.25)
	case "FMUL", "FMADD", "FMSUB", "FMLA", "FMLS":
		return firestormTiming(4, 0.25)
	case "FCMP":
		return firestormTiming(2, 1)
	case "FDIV", "FSQRT":
		switch width {
		case 16:
			if op == "FDIV" {
				return firestormTiming(7, 1)
			}
			return firestormTiming(8, 2)
		case 32:
			if op == "FDIV" {
				return firestormTiming(8, 1)
			}
			return firestormTiming(10, 2)
		case 64:
			if op == "FDIV" {
				return firestormTiming(10, 1)
			}
			return firestormTiming(13, 2)
		}
	case "TBL":
		if len(a) < 2 {
			return Perf{}
		}
		switch a[1].RegisterCount {
		case 1, 2:
			return firestormTiming(2, 0.25)
		case 3:
			return Perf{Latency: 4, TP: 0.5, Uops: 2}
		case 4:
			return Perf{Latency: 4, TP: 0.75, Uops: 3}
		}
	}
	return Perf{}
}

func firestormMemory(op string, e *disasm.Effects) Perf {
	reg := e.Operands[0]
	addr := e.Address
	if reg.RegisterCount != 0 {
		if reg.LaneBits == 0 || reg.RegisterCount > 4 {
			return Perf{}
		} // Single-lane transfers use different forms.
		return firestormStructure(op, reg, addr.PostIndex)
	}
	vector := reg.Register >= disasm.V0
	if vector && reg.Bits < 32 {
		return Perf{}
	}
	if addr.Writeback {
		switch op {
		case "LDP":
			if !vector {
				if reg.Bits == 64 {
					return Perf{TP: 0.407, Uops: 3}
				}
				return Perf{TP: 0.396, Uops: 3}
			}
		case "STP":
			if vector {
				if reg.Bits == 128 {
					return Perf{TP: 1, Uops: 2}
				}
				return Perf{TP: 0.5, Uops: 2}
			}
			if reg.Bits == 64 {
				return Perf{TP: 0.524, Uops: 1}
			}
			return Perf{TP: 0.51, Uops: 1}
		case "STR":
			if vector || reg.Bits == 32 {
				return Perf{TP: 0.5, Uops: 1}
			}
			return Perf{TP: 0.51, Uops: 1}
		case "LDR":
			if !vector {
				if reg.Bits == 32 && !addr.PostIndex {
					return Perf{TP: 0.366, Uops: 2}
				}
				return Perf{TP: 0.368, Uops: 2}
			}
		}
		return Perf{}
	}
	switch op {
	case "LDR", "LDRB", "LDRH", "LDRSB", "LDRSH", "LDRSW", "LDP":
		c := Perf{Latency: 4, TP: 0.333, Uops: 1, Upper: true}
		if op == "LDP" {
			c.Uops = 2
		}
		if vector {
			c.Latency = 9
			if op == "LDP" && reg.Bits == 128 {
				c.TP = 0.667
			}
			if reg.Bits == 128 && addr.Scale == 16 {
				c.Latency, c.Uops = 11, 2
			}
		}
		return c
	case "LDUR", "LDURB", "LDURH", "LDURSB", "LDURSH", "LDURSW":
		return Perf{TP: 0.333, Uops: 1}
	case "STR", "STUR", "STRB", "STRH", "STURB", "STURH", "STP":
		if vector && op == "STP" {
			if reg.Bits == 128 {
				return Perf{TP: 1, Uops: 2}
			}
			return Perf{TP: 0.5, Uops: 2}
		}
		if vector && reg.Bits == 128 && addr.Scale == 16 {
			return Perf{TP: 0.5, Uops: 2}
		}
		return Perf{TP: 0.5, Uops: 1}
	}
	return Perf{}
}

// Structure transfers have throughput and micro-op counts but no stable
// load latency. Half-width register lists can share memory operations.
func firestormStructure(op string, reg disasm.Operand, post bool) Perf {
	n := int(reg.RegisterCount)
	full := reg.Bits == 128
	mem := n
	if !full {
		mem = (n + 1) / 2
	}
	c := Perf{Uops: n}
	switch op {
	case "LD1":
		c.TP = float64(mem) / 3
	case "ST1":
		c.TP = float64(mem) / 2
	case "LD2", "LD3":
		c.Uops += mem
		c.TP = 1
		if op == "LD2" && !full {
			c.TP = 0.5
		}
	case "ST2", "ST3":
		c.Uops = 2 * mem
		c.TP = float64(mem) / 2
	case "ST4":
		c.Uops = 3 * mem
		c.TP = 1.26
		if full {
			c.TP = 2.5
		}
	case "LD4":
		c.Uops = 3 * mem
		c.TP = float64(mem) / 2
	case "LD1R", "LD2R", "LD3R", "LD4R":
		c.Uops = n + 1
		if n >= 3 && reg.LaneBits == 64 {
			c.Uops++
		}
		c.TP = []float64{0, 0.333, 0.5, 1, 1}[n]
	default:
		return Perf{}
	}
	if post {
		c.TP = max(1, c.TP)
	}
	return c
}
