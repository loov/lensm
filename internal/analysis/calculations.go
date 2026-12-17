package analysis

import (
	"fmt"
	"strconv"
	"strings"

	"loov.dev/lensm/internal/disasm"
)

func (f *LaneFlow) result(label string, sources ...Lane) {
	out := &f.Outputs[0]
	out.Lanes = append(out.Lanes, Lane{len(f.Inputs), len(f.Results)})
	f.Results = append(f.Results, LaneResult{label, sources})
}

func clearRegisters(op string, e *disasm.Effects) LaneFlow {
	regs := "Z0–Z7"
	if e.Writes.Has(disasm.X0 + 15) {
		regs = "Z0–Z15"
	}
	f := LaneFlow{Title: "Clear vector registers", Caption: "128-bit cells · each register", Outputs: []LaneGroup{{Name: regs}}}
	if op == "VZEROALL" {
		f.Inputs = []LaneGroup{laneGroup("Constant zero", 0, 1)}
		f.Outputs[0].Lanes = make([]Lane, 4)
		return f
	}
	f.Title = "Keep the low 128 bits"
	f.Inputs = []LaneGroup{laneGroup("Low bits", 0, 1), laneGroup("Zero", 1, 1)}
	f.result("A0", Lane{0, 0})
	for range 3 {
		f.result("0", Lane{1, 0})
	}
	return f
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
		switch precision := disasm.ScalarFloatBits(op); {
		case precision > 0:
			bits = precision
			total, scalar = bits, true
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
	case "SRI", "SLI":
		if len(a) != 3 || a[2].Kind != disasm.OperandImmediate {
			return LaneFlow{}
		}
		dir, keep := ">>", "high"
		if op == "SLI" {
			dir, keep = "<<", "low"
		}
		f.Title = fmt.Sprintf("Insert B %s %d · keep %s %d bits of A", dir, a[2].Immediate, keep, a[2].Immediate)
		symbol = "join"
		args = a[:2]
	default:
		return specialCalculation(op, a, bits)
	}
	maskResult := dst.Register >= disasm.K0 && dst.Register < disasm.K0+8 && (symbol == "=" || symbol == ">")
	if maskResult && len(args) == 2 {
		total = args[0].Bits
		f.Title = "One mask bit per comparison"
	}
	if !dst.Write || total < bits || len(args) == 0 || len(args) > 2 || (len(args) == 1) != unary {
		return LaneFlow{}
	}
	n := min(4, total/bits)
	if unary || symbol == "join" || symbol == "min" || symbol == "max" {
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
			if symbol == "min" || symbol == "max" || symbol == "join" {
				label = fmt.Sprintf("%s(A%d,B%d)", symbol, j, j)
			}
			f.result(label, left, Lane{1, j})
		}
	}
	if maskResult {
		f.Caption = fmt.Sprintf("%d-bit inputs · showing %d of %d mask bits", bits, n, total/bits)
	}
	f.arithmeticExample(symbol, maskResult)
	return f
}

func specialCalculation(op string, a []disasm.Operand, bits int) LaneFlow {
	dst := a[0]
	f := LaneFlow{Outputs: []LaneGroup{{Name: laneName(dst)}}}
	switch op {
	case "FMLA", "FMLS", "MLA", "MLS":
		return multiplyAddFlow(op, a, bits)
	case "ADDP", "FADDP", "ADDV", "UADDLV", "SADDLV":
		return sumFlow(a, op)
	case "PMOVMSKB", "MOVMSKPS", "MOVMSKPD":
		n := min(4, a[1].Bits/bits)
		if n == 0 {
			return LaneFlow{}
		}
		f.Title = fmt.Sprintf("Pack bit %d from each lane", bits-1)
		f.Caption = laneCaption(bits, n, a[1].Bits/bits)
		f.Inputs = []LaneGroup{laneGroup(laneName(a[1]), 0, n)}
		for j := range n {
			f.result(fmt.Sprintf("bit %d", j), Lane{0, j})
		}
		return f
	case "UCOMISD", "UCOMISS", "COMISD", "COMISS":
		f.Title = "Compare low lanes"
		f.Caption = fmt.Sprintf("%d-bit floating-point values", bits)
		f.Inputs = []LaneGroup{laneGroup(laneName(a[0]), 0, 1), laneGroup(laneName(a[1]), 1, 1)}
		f.Outputs[0].Name = "ZF, PF, CF"
		f.result("compare(A0, B0)", Lane{0, 0}, Lane{1, 0})
		return f
	case "CVTSI2SD", "CVTSI2SS", "CVTSD2SS", "CVTSS2SD", "CVTSD2SI", "CVTSS2SI", "CVTTSD2SI", "CVTTSS2SI":
		src := a[len(a)-1]
		typ := func(suffix string, width int) string {
			switch suffix {
			case "SS":
				return "float32"
			case "SD":
				return "float64"
			}
			return fmt.Sprintf("int%d", width)
		}
		from, to, _ := strings.Cut(op, "2")
		f.Title = "Convert scalar"
		if strings.HasPrefix(op, "CVTT") {
			f.Title = "Convert toward zero"
		}
		f.Caption = typ(from[len(from)-2:], src.Bits) + " to " + typ(to, dst.Bits) + " · low lane"
		f.Inputs = []LaneGroup{laneGroup(laneName(src), 0, 1)}
		f.result(typ(to, dst.Bits)+"(A0)", Lane{0, 0})
		return f
	default:
		// FMA3 encodes operand order before the two-letter precision suffix.
		if len(op) > 5 {
			switch op[:len(op)-5] {
			case "FMADD", "FMSUB", "FNMADD", "FNMSUB":
				switch op[len(op)-2:] {
				case "PS", "PD", "SS", "SD":
					return multiplyAddFlow(op, a, bits)
				}
			}
		}
		return blockCalculation(op, a)
	}
}

func multiplyAddFlow(op string, a []disasm.Operand, bits int) LaneFlow {
	if len(a) != 3 || !a[0].Read {
		return LaneFlow{}
	}
	total := a[0].Bits / bits
	if strings.HasSuffix(op, "SS") || strings.HasSuffix(op, "SD") {
		total = 1
	}
	n := min(2, total)
	f := LaneFlow{Title: "Multiply and accumulate", Caption: laneCaption(bits, n, total), Outputs: []LaneGroup{{Name: laneName(a[0])}}}
	for s, arg := range a {
		if arg.Bits < total*bits { // Indexed multipliers broadcast one lane.
			return LaneFlow{}
		}
		f.Inputs = append(f.Inputs, laneGroup(laneName(arg), s, n))
	}
	// The FMA suffix orders the two factors and the addend.
	x, y, z := 'B', 'C', 'A'
	if strings.Contains(op, "132") {
		x, y, z = 'A', 'C', 'B'
	}
	if strings.Contains(op, "213") {
		x, y, z = 'B', 'A', 'C'
	}
	f.Example = make(map[Lane]string)
	for j := range n {
		values := []int{2 + j, 3 + j, 4 + j}
		for s, g := range f.Inputs {
			for k := range s {
				if f.Inputs[k].Name == g.Name {
					values[s] = values[k]
					break
				}
			}
			f.Example[g.Lanes[j]] = strconv.Itoa(values[s])
		}
		mul, acc := values[x-'A']*values[y-'A'], values[z-'A']
		value := mul + acc
		product := fmt.Sprintf("%c%d×%c%d", x, j, y, j)
		addend := fmt.Sprintf("%c%d", z, j)
		label := product + "+" + addend
		if strings.HasPrefix(op, "FMSUB") {
			value = mul - acc
			label = product + "−" + addend
		}
		if op == "FMLS" || op == "MLS" || strings.HasPrefix(op, "FNMADD") {
			value = acc - mul
			label = addend + "−" + product
		}
		if strings.HasPrefix(op, "FNMSUB") {
			value = -mul - acc
			label = "−" + product + "−" + addend
		}
		f.result(label, Lane{0, j}, Lane{1, j}, Lane{2, j})
		f.Example[f.Outputs[0].Lanes[j]] = strconv.Itoa(value)
	}
	return f
}

func sumFlow(a []disasm.Operand, op string) LaneFlow {
	bits := int(a[1].LaneBits)
	if bits == 0 {
		return LaneFlow{}
	}
	total := a[1].Bits / bits
	f := LaneFlow{Title: "Sum across lanes", Outputs: []LaneGroup{{Name: laneName(a[0])}}}
	if op == "ADDP" || op == "FADDP" {
		f.Title = "Add adjacent pairs"
		n := min(4, total)
		f.Caption = fmt.Sprintf("%d-bit lanes", bits)
		if total > n {
			f.Caption += " · first two pairs per input"
		}
		for s, src := range a[1:] {
			f.Inputs = append(f.Inputs, laneGroup(laneName(src), s, n))
		}
		for s, g := range f.Inputs {
			for j := 0; j+1 < n; j += 2 {
				f.result(fmt.Sprintf("%c%d+%c%d", 'A'+s, j, 'A'+s, j+1), g.Lanes[j], g.Lanes[j+1])
			}
		}
		f.sumExample()
		return f
	}
	n := min(8, total)
	f.Caption = fmt.Sprintf("%d × %d bits to %d bits", total, bits, a[0].Bits)
	if total > n {
		f.Caption += " · two lanes per cell"
	}
	g := laneGroup(laneName(a[1]), 0, n)
	f.Inputs = []LaneGroup{g}
	f.result(fmt.Sprintf("sum of all %d lanes", total), g.Lanes...)
	if n == total {
		f.sumExample()
	}
	return f
}

// Block transforms mix data inside a block. Only show independent blocks.
func blockCalculation(op string, a []disasm.Operand) LaneFlow {
	dst := a[0]
	f := LaneFlow{Outputs: []LaneGroup{{Name: laneName(dst)}}}
	switch op {
	case "AESMC", "AESIMC":
		f.Title = "Mix columns"
		if op == "AESIMC" {
			f.Title = "Inverse column mix"
		}
		f.Caption = "One 32-bit column per cell"
		f.Inputs = []LaneGroup{laneGroup(laneName(a[1]), 0, 4)}
		for j := range 4 {
			f.result(fmt.Sprintf("mix(A%d)", j), Lane{0, j})
		}
	case "AESENC", "AESENCLAST", "AESDEC", "AESDECLAST", "AESE", "AESD":
		n := dst.Bits / 128
		f.Title = op + " · AES round"
		f.Caption = "128-bit blocks · A state, B round key"
		f.Inputs = []LaneGroup{laneGroup(laneName(a[len(a)-2]), 0, n), laneGroup(laneName(a[len(a)-1]), 1, n)}
		for j := range n {
			f.result(fmt.Sprintf("round(A%d,B%d)", j, j), Lane{0, j}, Lane{1, j})
		}
	case "PMULL", "PMULL2", "PCLMULQDQ":
		if len(a) < 3 {
			return LaneFlow{}
		}
		x, y := 0, 0
		src := a[1:]
		if op == "PCLMULQDQ" {
			imm := int(a[len(a)-1].Immediate)
			x, y = disasm.CLMulLane(imm, 0), disasm.CLMulLane(imm, 1)
			src = a[len(a)-3 : len(a)-1]
		} else if a[1].LaneBits != 64 {
			return LaneFlow{}
		} else if op == "PMULL2" {
			x, y = 1, 1
		}
		f.Title = "Carry-less multiply"
		f.Caption = "64-bit inputs to 128 bits"
		if dst.Bits > 128 {
			f.Caption += " · low block"
		}
		f.Inputs = []LaneGroup{{laneName(src[0]), []Lane{{0, x}}}, {laneName(src[1]), []Lane{{1, y}}}}
		f.result(fmt.Sprintf("clmul(A%d, B%d)", x, y), Lane{0, x}, Lane{1, y})
	case "GF2P8AFFINEQB":
		if len(a) < 3 {
			return LaneFlow{}
		}
		imm := uint8(a[len(a)-1].Immediate)
		f.Title = fmt.Sprintf("Transform bytes of A with B, XOR %#02x", imm)
		n := min(2, dst.Bits/64)
		f.Caption = laneCaption(64, n, dst.Bits/64) + " · B holds 8×8 matrices"
		f.Inputs = []LaneGroup{laneGroup(laneName(a[len(a)-3]), 0, n), laneGroup(laneName(a[len(a)-2]), 1, n)}
		for j := range n {
			f.result(fmt.Sprintf("affine(A%d,B%d)", j, j), Lane{0, j}, Lane{1, j})
		}
	default:
		return LaneFlow{}
	}
	return f
}
