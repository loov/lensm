package analysis

import (
	"fmt"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

func (f *LaneFlow) result(label string, sources ...Lane) {
	out := &f.Outputs[0]
	out.Lanes = append(out.Lanes, Lane{len(f.Inputs), len(f.Results)})
	f.Results = append(f.Results, LaneResult{label, sources})
}

func calculationFlow(op string, e *disasm.Effects) LaneFlow {
	a := e.Operands
	dst := a[0]
	f := LaneFlow{Title: "Lane arithmetic", Outputs: []LaneGroup{{Name: laneName(dst)}}}
	if e.Zero && dst.Write {
		f.Title = "Clear vector"
		f.Caption = fmt.Sprintf("All %d bits become zero", dst.Bits)
		f.Inputs = []LaneGroup{laneGroup("Constant zero", 0, 1)}
		f.Outputs[0].Lanes = make([]Lane, min(dst.Bits/32, 8))
		return f
	}
	op = strings.TrimPrefix(op, "V")
	bits := int(dst.LaneBits)
	total := dst.Bits
	scalar := false
	if bits == 0 {
		switch {
		case strings.HasSuffix(op, "SS"):
			bits, total, scalar = 32, 32, true
		case strings.HasSuffix(op, "SD"):
			bits, total, scalar = 64, 64, true
		case strings.HasSuffix(op, "PS"):
			bits = 32
		case strings.HasSuffix(op, "PD"):
			bits = 64
		case strings.HasSuffix(op, "B"):
			bits = 8
		case strings.HasSuffix(op, "W"):
			bits = 16
		case strings.HasSuffix(op, "Q"):
			bits = 64
		default:
			bits = 32
		}
	}
	args := a[1:]
	if dst.Read {
		args = a
	}
	symbol := ""
	unary := false
	switch op {
	case "ADD", "FADD", "ADDSD", "ADDSS", "ADDPS", "ADDPD", "PADDB", "PADDW", "PADDD", "PADDQ":
		symbol = "+"
	case "SUB", "FSUB", "SUBSD", "SUBSS", "SUBPS", "SUBPD", "PSUBB", "PSUBW", "PSUBD", "PSUBQ":
		symbol = "−"
	case "MUL", "FMUL", "MULSD", "MULSS", "MULPS", "MULPD", "PMULLW", "PMULLD", "PMULLQ":
		symbol = "×"
	case "FDIV", "DIVSD", "DIVSS", "DIVPS", "DIVPD":
		symbol = "/"
	case "EOR", "PXOR", "PXORD", "PXORQ", "XORPS", "XORPD":
		symbol = "^"
	case "AND", "PAND", "PANDD", "PANDQ", "ANDPS", "ANDPD":
		symbol = "&"
	case "ORR", "POR", "PORD", "PORQ", "ORPS", "ORPD":
		symbol = "|"
	case "PCMPEQB", "PCMPEQW", "PCMPEQD", "PCMPEQQ", "CMEQ", "FCMEQ":
		f.Title = "Equal lanes set all bits"
		symbol = "="
	case "PCMPGTB", "PCMPGTW", "PCMPGTD", "PCMPGTQ", "CMGT", "FCMGT":
		f.Title = "Greater lanes set all bits"
		symbol = ">"
	case "MINSS", "MINSD", "MINPS", "MINPD", "FMIN", "UMIN", "SMIN":
		symbol = "min"
	case "MAXSS", "MAXSD", "MAXPS", "MAXPD", "FMAX", "UMAX", "SMAX":
		symbol = "max"
	case "SHL", "PSLLW", "PSLLD", "PSLLQ", "USHR", "SSHR", "PSRLW", "PSRLD", "PSRLQ", "PSRAW", "PSRAD", "PSRAQ":
		if len(args) != 2 || args[1].Kind != disasm.OperandImmediate {
			return LaneFlow{}
		}
		dir := ">>"
		if op == "SHL" || strings.HasPrefix(op, "PSLL") {
			dir = "<<"
		}
		f.Title = "Shift each lane"
		symbol = fmt.Sprintf("%s%d", dir, uint8(args[1].Immediate))
		args = args[:1]
		unary = true
	case "CNT", "POPCNTB", "POPCNTW", "POPCNTD", "POPCNTQ":
		f.Title = "Count set bits"
		symbol = "pop"
		unary = true
	case "SQRTSS", "SQRTSD", "SQRTPS", "SQRTPD", "FSQRT":
		symbol = "sqrt"
		unary = true
		args = a[len(a)-1:]
	default:
		return LaneFlow{}
	}
	if !dst.Write || total < bits || len(args) == 0 || len(args) > 2 || (len(args) == 1) != unary {
		return LaneFlow{}
	}
	n := min(4, total/bits)
	if len(symbol) > 1 {
		n = min(3, n)
	}
	f.Caption = laneCaption(bits, n, total/bits)
	if scalar {
		f.Caption = fmt.Sprintf("Low %d bits only", bits)
	}
	for s, arg := range args {
		if arg.Bits < total || !arg.Read {
			return LaneFlow{}
		}
		f.Inputs = append(f.Inputs, laneGroup(laneName(arg), s, n))
	}
	for j := range n {
		left := Lane{0, j}
		if unary {
			label := fmt.Sprintf("A%d%s", j, symbol)
			if symbol == "pop" || symbol == "sqrt" {
				label = fmt.Sprintf("%s(A%d)", symbol, j)
			}
			f.result(label, left)
		} else {
			label := fmt.Sprintf("A%d%sB%d", j, symbol, j)
			if symbol == "min" || symbol == "max" {
				label = fmt.Sprintf("%s(A%d,B%d)", symbol, j, j)
			}
			f.result(label, left, Lane{1, j})
		}
	}
	return f
}
