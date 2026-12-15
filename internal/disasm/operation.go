package disasm

// Operation groups instructions with the same calculation. Operand
// widths, flag effects and implicit inputs still come from Effects.
type Operation uint8

const (
	OpOther Operation = iota
	OpAddress
	OpMove
	OpAdd
	OpSubtract
	OpMultiply
	OpDivide
	OpAnd
	OpOr
	OpXor
	OpCompare
	OpTest
	OpLeftShift
	OpCall
)

func (ix Inst) Operation() Operation { return operation(ix.Mnemonic) }

func operation(op string) Operation {
	switch op {
	case "LEA":
		return OpAddress
	case "MOV", "FMOV", "LDR", "STR", "LDUR", "STUR":
		return OpMove
	case "ADD", "ADDS", "ADDSS", "ADDSD", "FADD":
		return OpAdd
	case "SUB", "SUBS", "SUBSS", "SUBSD", "FSUB":
		return OpSubtract
	case "MUL", "IMUL", "MULSD", "MULSS", "FMUL":
		return OpMultiply
	case "SDIV", "UDIV", "IDIV", "DIV", "FDIV", "DIVSD", "DIVSS":
		return OpDivide
	case "AND", "ANDS":
		return OpAnd
	case "OR", "ORR":
		return OpOr
	case "XOR", "EOR", "PXOR", "XORPS", "XORPD", "VXORPS", "VXORPD", "VPXOR", "VPXORD", "VPXORQ":
		return OpXor
	case "CMP":
		return OpCompare
	case "TEST", "TST":
		return OpTest
	case "CALL", "BL", "BLR":
		return OpCall
	case "SHL", "LSL":
		return OpLeftShift
	}
	return OpOther
}

func (ix Inst) IndirectCall() bool {
	e := ix.Effects
	if e == nil || e.Flow != FlowCall || len(e.Operands) == 0 {
		return false
	}
	switch e.Operands[0].Kind {
	case OperandRegister, OperandMemory, OperandOffset:
		return true
	}
	return false
}
