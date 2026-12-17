package disasm

import (
	"strconv"
	"strings"

	arm "golang.org/x/arch/arm64/arm64asm"
)

func armRegister(r arm.Reg) (Register, int) {
	switch {
	case r == arm.WZR:
		return NoRegister, 32
	case r == arm.XZR:
		return NoRegister, 64
	case r <= arm.W30:
		return X0 + Register(r-arm.W0), 32
	case r <= arm.X30:
		return X0 + Register(r-arm.X0), 64
	case r >= arm.B0 && r <= arm.Q31:
		return V0 + Register(r&31), 8 << ((r - arm.B0) / 32)
	}
	return NoRegister, 0
}

func armBase(r arm.RegSP) Register {
	if arm.Reg(r) == arm.SP || arm.Reg(r) == arm.WSP {
		return SP
	}
	return X0 + Register(r&31)
}

func armOperand(arg arm.Arg, text string) (Register, int) {
	switch r := arg.(type) {
	case arm.Reg:
		return armRegister(r)
	case arm.RegSP:
		if arm.Reg(r) <= arm.WSP {
			return armBase(r), 32
		}
		return armBase(r), 64
	case arm.RegExtshiftAmount:
		// x/arch keeps the shifted register private.
		name, _, _ := strings.Cut(text, ",")
		if strings.HasPrefix(name, "W") {
			return armName(name), 32
		}
		return armName(name), 64
	}
	return NoRegister, 0
}

func armEffects(in arm.Inst) *Effects {
	e := new(Effects)
	op := in.Op.String()
	destinations := 1
	accumulate := false
	vectorMemoryBits := 0
	switch op {
	case "NOP":
		return e
	case "MOV", "MOVZ", "MOVN", "MOVK", "MVN", "ADD", "SUB", "NEG", "MUL", "MADD", "MSUB", "SMULH", "UMULH", "SDIV", "UDIV", "AND", "ORR", "EOR", "BIC", "LSL", "LSR", "ASR", "ROR", "CLZ", "RBIT", "REV", "UBFX", "SXTW", "UXTB", "UXTH", "FMOV", "FADD", "FSUB", "FMUL", "FDIV", "FMADD", "FMSUB", "FNEG", "FABS", "FSQRT", "ADR", "ADRP":
	case "UBFIZ", "SBFX", "SBFIZ", "SXTB", "SXTH", "EON", "UMULL", "SMULL", "SCVTF", "UCVTF", "FCVT", "FCVTZS", "FCVTZU":
	case "BFI", "BFXIL":
		accumulate = true
	case "DUP", "INS", "UMOV", "SMOV", "MOVI", "MVNI", "EXT", "NOT", "ORN", "CNT", "REV16", "REV32", "REV64",
		"CMEQ", "CMGE", "CMGT", "CMHI", "CMHS", "CMLE", "CMLT", "CMTST", "FCMEQ", "FCMGE", "FCMGT",
		"ADDP", "ADDV", "UADDLV", "SADDLV", "UMAX", "UMIN", "SMAX", "SMIN", "UMAXV", "UMINV", "SMAXV", "SMINV",
		"FADDP", "FMAX", "FMIN", "FMAXP", "FMINP", "FMULX", "FMAXNM", "FMINNM",
		"SHL", "USHR", "SSHR", "USHL", "SSHL", "RSHRN", "SHRN", "TBL", "TRN1", "TRN2", "ZIP1", "ZIP2", "UZP1", "UZP2",
		"AESMC", "AESIMC", "PMUL", "PMULL", "PMULL2":
	case "AESE", "AESD", "SRI", "SLI", "TBX", "BIT", "BIF", "BSL", "FMLA", "FMLS", "MLA", "MLS", "UMLAL", "SMLAL", "UMLSL", "SMLSL":
		accumulate = true
	case "LD1", "LD2", "LD3", "LD4", "LD1R", "LD2R", "LD3R", "LD4R":
		e.Load = true
	case "ST1", "ST2", "ST3", "ST4":
		e.Store = true
		destinations = 0
	case "CMP", "CMN", "TST", "FCMP":
		destinations = 0
		e.access(NZCV, false, true)
	case "ADDS", "SUBS", "ANDS", "NEGS":
		e.access(NZCV, false, true)
	case "CNEG", "CINC", "CINV", "CSEL", "CSET", "CSETM", "CSINC", "CSINV", "CSNEG", "FCSEL", "ADC", "SBC":
		e.access(NZCV, true, false)
	case "LDR", "LDUR", "LDRB", "LDRH", "LDRSB", "LDRSH", "LDRSW", "LDURB", "LDURH", "LDURSB", "LDURSH", "LDURSW", "LDAR", "LDARB", "LDARH", "LDXR", "LDXRB", "LDXRH", "LDAXR", "LDAXRB", "LDAXRH":
		e.Load = true
	case "LDP", "LDPSW", "LDXP", "LDAXP":
		e.Load = true
		destinations = 2
	case "STR", "STUR", "STRB", "STRH", "STURB", "STURH", "STP", "STLR", "STLRB", "STLRH":
		e.Store = true
		destinations = 0
	case "STXR", "STXRB", "STXRH", "STLXR", "STLXRB", "STLXRH", "STXP", "STLXP":
		e.Store = true
		e.Partial = "The store succeeds only if the exclusive reservation is still valid."
	case "BL", "BLR":
		e.Flow = FlowCall
		destinations = 0
		e.access(X0+30, false, true)
	case "B", "BR":
		e.Flow = FlowJump
		destinations = 0
		if _, ok := in.Args[0].(arm.Cond); ok {
			e.Flow = FlowBranch
			e.access(NZCV, true, false)
		}
	case "CBZ", "CBNZ", "TBZ", "TBNZ":
		e.Flow = FlowBranch
		destinations = 0
	case "RET":
		e.Flow = FlowReturn
		destinations = 0
		if in.Args[0] == nil {
			e.access(X0+30, true, false)
		}
	default:
		return nil
	}
	// Include any shift in the comparison. EOR X0, X1, X1, LSL #1
	// still depends on X1.
	e.Zero = (op == "EOR" || op == "SUB" || op == "SUBS") && in.Args[1].String() == in.Args[2].String()
	for i, arg := range in.Args {
		if arg == nil {
			break
		}
		a := Operand{Text: arg.String(), Read: !e.Zero && (i >= destinations || op == "MOVK" || accumulate), Write: i < destinations}
		switch v := arg.(type) {
		case arm.Reg, arm.RegSP, arm.RegExtshiftAmount:
			reg, bits := armOperand(v, a.Text)
			if bits == 0 {
				return nil
			}
			a.Kind, a.Bits, a.Register = OperandRegister, bits, reg
			e.touch(reg, when(a.Read, lowBytes(bits)), when(a.Write, AllBytes))
		case arm.RegisterWithArrangement, arm.RegisterWithArrangementAndIndex:
			// The immediate forms insert bits in the old destination.
			if i == 0 && in.Args[2] == nil && (op == "ORR" || op == "BIC") {
				a.Read = true
			}
			width, mem := e.armVector(&a, strings.HasPrefix(op, "LD") && strings.HasSuffix(op, "R"))
			if width == 0 {
				return nil
			}
			a.Kind, a.Bits = OperandRegister, width
			vectorMemoryBits = mem
		case arm.MemImmediate:
			addr := &Address{Base: armBase(v.Base), Writeback: v.Mode != arm.AddrOffset, PostIndex: v.Mode == arm.AddrPostIndex || v.Mode == arm.AddrPostReg}
			if v.Mode == arm.AddrPostReg {
				_, reg, ok := strings.Cut(a.Text, "], ")
				if !ok {
					return nil
				}
				addr.Index = armName(reg)
				e.access(addr.Index, true, false)
			}
			a.Kind, a.Read, a.Write = OperandMemory, e.Load, e.Store

			// x/arch exposes the mode but keeps the displacement private.
			if _, offset, ok := strings.Cut(a.Text, "#"); ok {
				n, err := strconv.ParseInt(strings.TrimRight(offset, "]!"), 10, 64)
				if err != nil {
					return nil
				}
				addr.Disp = n
			}
			e.Address = addr
			e.access(addr.Base, true, addr.Writeback)
		case arm.MemExtend:
			a.Kind, a.Read, a.Write = OperandMemory, e.Load, e.Store
			e.access(armBase(v.Base), true, false)
			index, _ := armRegister(v.Index)
			e.access(index, true, false)
			e.Address = &Address{Base: armBase(v.Base), Index: index}
			if !v.ShiftMustBeZero {
				e.Address.Scale = 1 << v.Amount
			}
		case arm.Cond:
			a.Kind = OperandCondition
		case arm.PCRel:
			a.Immediate = int64(v)
			a.Kind = OperandRelative
			if e.Load {
				a.Kind = OperandMemory
			}
		case arm.Imm:
			a.Kind, a.Immediate = OperandImmediate, int64(v.Imm)
		case arm.Imm64:
			a.Kind, a.Immediate = OperandImmediate, int64(v.Imm)
		case arm.ImmShift, arm.Imm_fp:
			a.Kind = OperandImmediate
		default:
			return nil
		}
		if a.Kind == OperandMemory && i > 0 {
			a.Bits = e.Operands[0].Bits
			if vectorMemoryBits > 0 {
				a.Bits = vectorMemoryBits
			}
			switch op {
			case "LDRB", "LDRSB", "LDURB", "LDURSB", "STRB", "STURB", "LDARB", "STLRB", "LDXRB", "LDAXRB", "STXRB", "STLXRB":
				a.Bits = 8
			case "LDRH", "LDRSH", "LDURH", "LDURSH", "STRH", "STURH", "LDARH", "STLRH", "LDXRH", "LDAXRH", "STXRH", "STLXRH":
				a.Bits = 16
			case "LDRSW", "LDURSW":
				a.Bits = 32
			case "STXR", "STLXR":
				a.Bits = e.Operands[1].Bits
			case "STXP", "STLXP":
				a.Bits = e.Operands[1].Bits * 2
			case "LDP", "STP", "LDXP", "LDAXP":
				a.Bits *= 2
			case "LDPSW":
				a.Bits = 64
			}
		}
		e.Operands = append(e.Operands, a)
	}
	return e
}

// x/arch keeps vector lists and lane indices private. Its decoder
// spells them as V0.4S, {V0.4S-V3.4S}, {V31.B, V0.B}[1], etc.
func (e *Effects) armVector(a *Operand, replicate bool) (width, memoryBits int) {
	list, index, indexed := strings.Cut(a.Text, "[")
	list = strings.Trim(list, "{}")
	first, rest, span := strings.Cut(list, "-")
	count := strings.Count(list, ",") + 1
	if !span {
		first, _, _ = strings.Cut(list, ",")
	}
	reg, shape, ok := strings.Cut(first, ".")
	if !ok || len(shape) == 0 {
		return 0, 0
	}
	start, err := strconv.Atoi(strings.TrimPrefix(reg, "V"))
	if err != nil || start < 0 || start > 31 {
		return 0, 0
	}
	if span {
		end, _, _ := strings.Cut(rest, ".")
		stop, err := strconv.Atoi(strings.TrimPrefix(end, "V"))
		if err != nil || stop < start || stop > 31 {
			return 0, 0
		}
		count = stop - start + 1
	}
	size := strings.IndexByte("BHSDQ", shape[len(shape)-1])
	if size < 0 {
		return 0, 0
	}
	bits := 8 << size
	lanes := 1
	if len(shape) > 1 {
		lanes, err = strconv.Atoi(shape[:len(shape)-1])
		if err != nil || lanes <= 0 || lanes*bits > 128 {
			return 0, 0
		}
	}
	if !indexed {
		a.LaneBits = uint8(bits)
	}
	width = lanes * bits
	read, write := lowBytes(width), AllBytes
	if indexed {
		lane, err := strconv.Atoi(strings.TrimSuffix(index, "]"))
		if err != nil || lane < 0 || (lane+1)*bits > 128 {
			return 0, 0
		}
		read = lowBytes(bits) << (lane * bits / 8)
		write = read
	}
	a.Register, a.RegisterCount = V0+Register(start), uint8(count)
	for j := 0; j < count; j++ {
		reg := V0 + Register((start+j)%32)
		e.touch(reg, when(a.Read, read), when(a.Write, write))
	}
	if replicate {
		return width, count * bits
	}
	return width, count * width
}
