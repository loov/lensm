package disasm

import (
	"strings"

	arm "golang.org/x/arch/arm64/arm64asm"
)

func armRegister(text string) (string, int) {
	reg, _, _ := strings.Cut(text, ",")
	switch reg[0] {
	case 'W':
		if reg == "WSP" {
			return "SP", 32
		}
		return "X" + reg[1:], 32
	case 'X':
		return reg, 64
	case 'S':
		if reg == "SP" {
			return reg, 64
		}
		return "V" + reg[1:], 32
	case 'D':
		return "V" + reg[1:], 64
	case 'Q':
		return "V" + reg[1:], 128
	case 'H':
		return "V" + reg[1:], 16
	case 'B':
		return "V" + reg[1:], 8
	}
	return reg, 0
}

func armEffects(in arm.Inst) *Effects {
	e := new(Effects)
	op := in.Op.String()
	destinations := 1
	switch op {
	case "NOP":
		return e
	case "MOV", "MOVZ", "MOVN", "MOVK", "MVN", "ADD", "SUB", "NEG", "MUL", "MADD", "MSUB", "SMULH", "UMULH", "SDIV", "UDIV", "AND", "ORR", "EOR", "BIC", "LSL", "LSR", "ASR", "ROR", "CLZ", "RBIT", "REV", "UBFX", "SXTW", "UXTB", "UXTH", "FMOV", "FADD", "FSUB", "FMUL", "FDIV", "FMADD", "FMSUB", "FNEG", "FABS", "FSQRT", "ADR", "ADRP":
	case "CMP", "CMN", "TST", "FCMP":
		destinations = 0
		e.access("NZCV", false, true)
	case "ADDS", "SUBS", "ANDS", "NEGS":
		e.access("NZCV", false, true)
	case "CSEL", "CSET", "CSETM", "CSINC", "CSINV", "CSNEG", "FCSEL", "ADC", "SBC":
		e.access("NZCV", true, false)
	case "LDR", "LDUR", "LDRB", "LDRH", "LDRSB", "LDRSH", "LDRSW", "LDURB", "LDURH", "LDURSW", "LDAR":
		e.Load = true
	case "LDP", "LDPSW":
		e.Load = true
		destinations = 2
	case "STR", "STUR", "STRB", "STRH", "STURB", "STURH", "STP", "STLR":
		e.Store = true
		destinations = 0
	case "BL", "BLR":
		e.Flow = FlowCall
		destinations = 0
		e.access("X30", false, true)
	case "B", "BR":
		e.Flow = FlowJump
		destinations = 0
		if _, ok := in.Args[0].(arm.Cond); ok {
			e.Flow = FlowBranch
			e.access("NZCV", true, false)
		}
	case "CBZ", "CBNZ", "TBZ", "TBNZ":
		e.Flow = FlowBranch
		destinations = 0
	case "RET":
		e.Flow = FlowReturn
		destinations = 0
		if in.Args[0] == nil {
			e.access("X30", true, false)
		}
	default:
		return nil
	}
	// Include any shift in the comparison. EOR X0, X1, X1, LSL #1
	// still depends on X1.
	zero := (op == "EOR" || op == "SUB" || op == "SUBS") && in.Args[1].String() == in.Args[2].String()
	for i, arg := range in.Args {
		if arg == nil {
			break
		}
		a := Operand{Text: arg.String(), Read: !zero && (i >= destinations || op == "MOVK"), Write: i < destinations}
		switch v := arg.(type) {
		case arm.Reg, arm.RegSP, arm.RegExtshiftAmount:
			name, bits := armRegister(a.Text)
			if bits == 0 {
				return nil
			}
			a.Kind, a.Bits = OperandRegister, bits
			e.access(name, a.Read, a.Write)
		case arm.MemImmediate:
			if v.Mode == arm.AddrPostReg {
				return nil
			}
			a.Kind, a.Read, a.Write = OperandMemory, e.Load, e.Store
			e.access(v.Base.String(), true, v.Mode == arm.AddrPostIndex || v.Mode == arm.AddrPreIndex)
		case arm.MemExtend:
			a.Kind, a.Read, a.Write = OperandMemory, e.Load, e.Store
			e.access(v.Base.String(), true, false)
			name, _ := armRegister(v.Index.String())
			e.access(name, true, false)
		case arm.Cond:
			a.Kind = OperandCondition
		case arm.PCRel:
			a.Kind = OperandRelative
			if e.Load {
				a.Kind = OperandMemory
			}
		case arm.Imm, arm.Imm64, arm.ImmShift, arm.Imm_fp:
			a.Kind = OperandImmediate
		default:
			return nil
		}
		if a.Kind == OperandMemory && i > 0 {
			a.Bits = e.Operands[0].Bits
			switch op {
			case "LDRB", "LDRSB", "LDURB", "STRB", "STURB":
				a.Bits = 8
			case "LDRH", "LDRSH", "LDURH", "STRH", "STURH":
				a.Bits = 16
			case "LDRSW", "LDURSW":
				a.Bits = 32
			case "LDP", "STP":
				a.Bits *= 2
			case "LDPSW":
				a.Bits = 64
			}
		}
		e.Operands = append(e.Operands, a)
	}
	return e
}
