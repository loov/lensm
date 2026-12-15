package asmhelp

import (
	"strconv"
	"strings"

	"loov.dev/lensm/internal/asmref"
)

func canonicalNativeMnemonic(mnemonic string) string {
	switch {
	case mnemonic == "ADDS":
		return "ADD"
	case mnemonic == "SUBS":
		return "SUB"
	case mnemonic == "ANDS":
		return "AND"
	case strings.HasPrefix(mnemonic, "LDR"):
		return "LDR"
	case strings.HasPrefix(mnemonic, "LDUR"):
		return "LDUR"
	case strings.HasPrefix(mnemonic, "STR"):
		return "STR"
	case strings.HasPrefix(mnemonic, "STUR"):
		return "STUR"
	case strings.HasPrefix(mnemonic, "CMOV"):
		return "CMOV"
	case strings.HasPrefix(mnemonic, "SET"):
		return "SET"
	case strings.HasPrefix(mnemonic, "MOVZ"), strings.HasPrefix(mnemonic, "MOVSX"), strings.HasPrefix(mnemonic, "MOVSXD"):
		return "MOVZX"
	case mnemonic == "CQTO":
		return "CQO"
	case strings.HasPrefix(mnemonic, "B."):
		condition := strings.TrimPrefix(mnemonic, "B.")
		switch condition {
		case "EQ":
			return "BEQ"
		case "NE":
			return "BNE"
		case "GT":
			return "BGT"
		case "GE":
			return "BGE"
		case "LT":
			return "BLT"
		case "LE":
			return "BLE"
		case "HI":
			return "BHI"
		case "HS", "CS":
			return "BHS"
		case "LO", "CC":
			return "BLO"
		case "LS":
			return "BLS"
		case "MI":
			return "BMI"
		case "PL":
			return "BPL"
		case "VS":
			return "BVS"
		case "VC":
			return "BVC"
		case "AL", "NV":
			// Both encode "always" on modern cores.
			return "B"
		}
	}
	for _, base := range []string{"PUSH", "POP", "CALL", "JMP", "RET", "XCHG", "POPCNT", "BSWAP", "INC", "DEC", "NEG", "NOT"} {
		if mnemonic == base+"B" || mnemonic == base+"W" || mnemonic == base+"L" || mnemonic == base+"Q" {
			return base
		}
	}
	return mnemonic
}

func explainNativeEffect(mnemonic string, operands []string) string {
	operand := func(index int) string {
		if index >= len(operands) {
			return "target"
		}
		return strings.TrimSpace(strings.TrimPrefix(operands[index], "#"))
	}
	switch {
	case mnemonic == "PUSH":
		return "stack := push(stack, " + operand(0) + ")"
	case mnemonic == "POP":
		return operand(0) + " := pop(stack)"
	case mnemonic == "CALL" || mnemonic == "BL" || mnemonic == "BLR" || mnemonic == "JAL" || mnemonic == "JALR":
		return "call " + operand(0) + " and save the return address"
	case mnemonic == "RET":
		return "PC := saved return address"
	case mnemonic == "JMP" || mnemonic == "B" || mnemonic == "BR":
		return "PC := " + operand(0)
	case mnemonic == "JE" || mnemonic == "JZ" || mnemonic == "BEQ":
		return "if the compared values are equal (Z == 1), PC := " + operand(0)
	case mnemonic == "JNE" || mnemonic == "JNZ" || mnemonic == "BNE":
		return "if the compared values are not equal (Z == 0), PC := " + operand(0)
	case mnemonic == "BGT":
		return "if signed greater than (Z == 0 and N == V), PC := " + operand(0)
	case mnemonic == "BGE":
		return "if signed greater than or equal (N == V), PC := " + operand(0)
	case mnemonic == "BLT":
		return "if signed less than (N != V), PC := " + operand(0)
	case mnemonic == "BLE":
		return "if signed less than or equal (Z == 1 or N != V), PC := " + operand(0)
	case mnemonic == "JG":
		return "if signed greater than (ZF == 0 and SF == OF), PC := " + operand(0)
	case mnemonic == "JGE":
		return "if signed greater than or equal (SF == OF), PC := " + operand(0)
	case mnemonic == "JL":
		return "if signed less than (SF != OF), PC := " + operand(0)
	case mnemonic == "JLE":
		return "if signed less than or equal (ZF == 1 or SF != OF), PC := " + operand(0)
	case mnemonic == "BHI":
		return "if unsigned higher than (C == 1 and Z == 0), PC := " + operand(0)
	case mnemonic == "BHS":
		return "if unsigned higher than or equal (C == 1), PC := " + operand(0)
	case mnemonic == "BLO":
		return "if unsigned lower than (C == 0), PC := " + operand(0)
	case mnemonic == "BLS":
		return "if unsigned lower than or equal (C == 0 or Z == 1), PC := " + operand(0)
	case mnemonic == "BMI":
		return "if negative (N == 1), PC := " + operand(0)
	case mnemonic == "BPL":
		return "if positive or zero (N == 0), PC := " + operand(0)
	case mnemonic == "BVS":
		return "if overflow (V == 1), PC := " + operand(0)
	case mnemonic == "BVC":
		return "if no overflow (V == 0), PC := " + operand(0)
	case mnemonic == "JA":
		return "if unsigned above (CF == 0 and ZF == 0), PC := " + operand(0)
	case mnemonic == "JAE":
		return "if unsigned above or equal (CF == 0), PC := " + operand(0)
	case mnemonic == "JB":
		return "if unsigned below (CF == 1), PC := " + operand(0)
	case mnemonic == "JBE":
		return "if unsigned below or equal (CF == 1 or ZF == 1), PC := " + operand(0)
	case mnemonic == "CBZ":
		return "if " + operand(0) + " == 0, PC := " + operand(1)
	case mnemonic == "CBNZ":
		return "if " + operand(0) + " != 0, PC := " + operand(1)
	case mnemonic == "TBZ":
		return "if bit " + operand(1) + " of " + operand(0) + " == 0, PC := " + operand(2)
	case mnemonic == "TBNZ":
		return "if bit " + operand(1) + " of " + operand(0) + " != 0, PC := " + operand(2)
	case mnemonic == "INC":
		return operand(0) + " := " + operand(0) + " + 1"
	case mnemonic == "DEC":
		return operand(0) + " := " + operand(0) + " - 1"
	case mnemonic == "NEG":
		return operand(0) + " := -" + operand(0)
	case mnemonic == "NOT":
		return operand(0) + " := ^" + operand(0)
	case mnemonic == "SET":
		return operand(0) + " := condition ? 1 : 0"
	case mnemonic == "NOP":
		return "state is unchanged"
	case mnemonic == "SYSCALL" || mnemonic == "SVC" || mnemonic == "INT":
		return "transfer control to the operating system"
	case mnemonic == "MFENCE" || mnemonic == "LFENCE" || mnemonic == "SFENCE" || mnemonic == "DMB" || mnemonic == "DSB" || mnemonic == "ISB":
		return "wait for the ordered accesses to complete"
	case mnemonic == "PAUSE" || mnemonic == "YIELD":
		return "temporarily yield processor execution resources"
	case mnemonic == "HLT" || mnemonic == "WFI":
		return "wait until an interrupt or event occurs"
	case mnemonic == "CQO" || mnemonic == "CDQ" || mnemonic == "CWD" || mnemonic == "CBW":
		return "extend the accumulator's sign into the high half"
	case mnemonic == "XCHG" || mnemonic == "SWAP":
		return operand(0) + ", " + operand(1) + " := " + operand(1) + ", " + operand(0)
	}
	return ""
}

func explainNativeInstruction(mnemonic string, operands []string) string {
	if len(operands) == 0 {
		return ""
	}
	// Registers prefixed with % and immediates prefixed with $ identify GNU
	// x86/AT&T syntax, whose source-first operand order agrees with the
	// source-first Plan 9 rewrites (hence the empty arch: the "amd64" CMP
	// rewrite is natural-order, which would be wrong for AT&T).
	if strings.Contains(strings.Join(operands, " "), "%") || strings.HasPrefix(strings.TrimSpace(operands[0]), "$") {
		if help, ok := ForInstruction("", "", mnemonic+" "+strings.Join(operands, ", ")); ok {
			if help.Explanation != "" {
				return help.Explanation
			}
		}
		return explainNativeX86Effect(mnemonic, operands)
	}

	value := formatNativeValue
	if len(operands) >= 2 {
		destination := value(operands[0])
		switch {
		case mnemonic == "MOVZX", strings.HasPrefix(mnemonic, "MOV"):
			return destination + " := " + value(operands[1])
		case mnemonic == "LDR" || mnemonic == "LDUR" || mnemonic == "LOAD":
			return explainNativeAccess(destination, false, false, operands[1:])
		case mnemonic == "STR" || mnemonic == "STUR" || mnemonic == "STORE":
			return explainNativeAccess(value(operands[0]), true, false, operands[1:])
		case mnemonic == "LDP" && len(operands) >= 3:
			return explainNativeAccess(value(operands[0])+", "+value(operands[1]), false, true, operands[2:])
		case mnemonic == "STP" && len(operands) >= 3:
			return explainNativeAccess(value(operands[0])+", "+value(operands[1]), true, true, operands[2:])
		case mnemonic == "LEA", mnemonic == "ADR", mnemonic == "ADRP":
			return destination + " := address(" + value(operands[1]) + ")"
		case mnemonic == "ADD" || mnemonic == "ADC":
			return explainNativeDestinationFirst(destination, operands[1:], "+", value)
		case mnemonic == "SUB" || mnemonic == "SBB":
			return explainNativeDestinationFirst(destination, operands[1:], "-", value)
		case mnemonic == "MUL" || mnemonic == "IMUL" || mnemonic == "FMUL":
			return explainNativeDestinationFirst(destination, operands[1:], "*", value)
		case mnemonic == "MADD" && len(operands) >= 4:
			return destination + " := " + value(operands[1]) + " * " + value(operands[2]) + " + " + value(operands[3])
		case mnemonic == "MSUB" && len(operands) >= 4:
			return destination + " := " + value(operands[3]) + " - " + value(operands[1]) + " * " + value(operands[2])
		case mnemonic == "NEG", mnemonic == "NOT", mnemonic == "MVN":
			op := "^"
			if mnemonic == "NEG" {
				op = "-"
			}
			source := value(operands[1])
			if len(operands) > 2 {
				source = "(" + armShift(source, operands[2]) + ")"
			}
			return destination + " := " + op + source
		case mnemonic == "DIV" || mnemonic == "IDIV" || mnemonic == "SDIV" || mnemonic == "UDIV":
			return explainNativeDestinationFirst(destination, operands[1:], "/", value)
		case mnemonic == "AND":
			return explainNativeDestinationFirst(destination, operands[1:], "&", value)
		case mnemonic == "BIC":
			return explainNativeDestinationFirst(destination, operands[1:], "&^", value)
		case mnemonic == "OR" || mnemonic == "ORR":
			return explainNativeDestinationFirst(destination, operands[1:], "|", value)
		case mnemonic == "XOR" || mnemonic == "EOR":
			return explainNativeDestinationFirst(destination, operands[1:], "^", value)
		case mnemonic == "SHL" || mnemonic == "SAL" || mnemonic == "LSL":
			return explainNativeDestinationFirst(destination, operands[1:], "<<", value)
		case mnemonic == "SHR" || mnemonic == "LSR" || mnemonic == "SAR" || mnemonic == "ASR":
			return explainNativeDestinationFirst(destination, operands[1:], ">>", value)
		case mnemonic == "FADD":
			return explainNativeDestinationFirst(destination, operands[1:], "+", value)
		case mnemonic == "FSUB":
			return explainNativeDestinationFirst(destination, operands[1:], "-", value)
		case mnemonic == "FMADD" && len(operands) >= 4:
			return destination + " := " + value(operands[1]) + " * " + value(operands[2]) + " + " + value(operands[3])
		case mnemonic == "CMP":
			return "flags := compare(" + value(operands[0]) + ", " + value(operands[1]) + ")"
		case mnemonic == "TEST" || mnemonic == "TST":
			return "flags := " + value(operands[0]) + " & " + value(operands[1])
		case mnemonic == "CSEL" && len(operands) >= 4:
			return destination + " := condition(" + value(operands[3]) + ") ? " + value(operands[1]) + " : " + value(operands[2])
		case mnemonic == "CSET":
			return destination + " := condition(" + value(operands[1]) + ") ? 1 : 0"
		case mnemonic == "POPCNT":
			return destination + " := countOneBits(" + value(operands[1]) + ")"
		case mnemonic == "BSWAP" || mnemonic == "REV":
			return destination + " := reverseBytes(" + value(operands[1]) + ")"
		case mnemonic == "BSF" || mnemonic == "BSR" || mnemonic == "CLZ" || mnemonic == "CTZ":
			return destination + " := significantBitPosition(" + value(operands[1]) + ")"
		}
	}
	return ""
}

func explainNativeX86Effect(mnemonic string, operands []string) string {
	operand := func(index int) string {
		if index >= len(operands) {
			return "target"
		}
		return formatNativeValue(operands[index])
	}
	destination := operand(len(operands) - 1)
	switch mnemonic {
	case "POPCNT":
		return destination + " := countOneBits(" + operand(0) + ")"
	case "BSWAP":
		return destination + " := reverseBytes(" + destination + ")"
	case "XCHG":
		return operand(0) + ", " + operand(1) + " := " + operand(1) + ", " + operand(0)
	case "SET":
		return destination + " := condition ? 1 : 0"
	case "CMOV":
		return "if condition, " + destination + " := " + operand(0)
	}
	return explainNativeEffect(mnemonic, operands)
}

func formatNativeValue(operand string) string {
	operand = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(operand), "#"))
	if strings.HasPrefix(operand, "[") {
		return formatNativeMemory(operand)
	}
	return operand
}

func formatNativeMemory(operand string) string {
	_, address, _ := parseNativeMemory(operand)
	return "memory[" + address + "]"
}

// explainNativeAccess renders a load (store=false) or store through an
// ARM-style addressing mode — plain, pre-index ([base, #off]!) or
// post-index ([base], #off). regs is the register side, "x0" or "x0, x1";
// pair wraps the other side in pair(...) for LDP/STP.
func explainNativeAccess(regs string, store, pair bool, addressOperands []string) string {
	base, address, preIndex := parseNativeMemory(addressOperands[0])
	postIndex := len(addressOperands) > 1
	if postIndex {
		address = addNativeOffset(base, addressOperands[1])
	}
	return accessEffect(regs, store, pair, base, address, preIndex, postIndex)
}

func accessEffect(regs string, store, pair bool, base, address string, preIndex, postIndex bool) string {
	mem := "memory[" + address + "]"
	if preIndex || postIndex {
		mem = "memory[" + base + "]"
	}
	wrap := func(s string) string {
		if pair {
			return "pair(" + s + ")"
		}
		return s
	}
	effect := regs + " := " + wrap(mem)
	if store {
		effect = mem + " := " + wrap(regs)
	}
	if preIndex {
		return base + " := " + address + "; " + effect
	}
	if postIndex {
		effect += "; " + base + " := " + address
	}
	return effect
}

func parseNativeMemory(operand string) (base, address string, preIndex bool) {
	operand = strings.TrimSpace(operand)
	preIndex = strings.HasSuffix(operand, "!")
	inside := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(operand, "["), "!"), "]"))
	parts := asmref.SplitOperands(inside)
	base = strings.TrimSpace(parts[0])
	address = base
	if len(parts) == 3 {
		index := armShift(strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2]))
		address = addNativeOffset(base, index)
	} else if len(parts) > 1 {
		address = addNativeOffset(base, strings.Join(parts[1:], ", "))
	}
	return base, address, preIndex
}

// A scaled index counts elements. Show the byte stride and keep any
// extension before the scaling operation.
func armShift(reg, modifier string) string {
	fields := strings.Fields(strings.ToUpper(modifier))
	if len(fields) == 0 || len(fields) > 2 {
		return reg + ", " + modifier
	}
	index := reg
	switch fields[0] {
	case "LSL", "LSR", "ASR", "ROR":
		if len(fields) != 2 {
			return reg + ", " + modifier
		}
	case "SXTW":
		index = "int32(" + reg + ")"
	case "UXTW":
		index = "uint32(" + reg + ")"
	case "SXTX":
		index = "int64(" + reg + ")"
	default:
		return reg + " " + modifier
	}
	if len(fields) == 1 {
		return index
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(fields[1], "#"), 0, 6)
	if err != nil {
		return reg + " " + modifier
	}
	if n == 0 {
		return index
	}
	switch fields[0] {
	case "LSR":
		return reg + " >> " + strconv.Itoa(int(n))
	case "ASR":
		return "signed(" + reg + ") >> " + strconv.Itoa(int(n))
	case "ROR":
		return "rotateRight(" + reg + ", " + strconv.Itoa(int(n)) + ")"
	}
	if n > 4 {
		return index + " << " + strconv.Itoa(int(n))
	}
	return index + " * " + strconv.Itoa(1<<n)
}

func addNativeOffset(base, offset string) string {
	offset = strings.TrimSpace(strings.ReplaceAll(offset, "#", ""))
	if after, ok := strings.CutPrefix(offset, "-"); ok {
		return base + " - " + after
	}
	return base + " + " + offset
}

func explainNativeDestinationFirst(destination string, sources []string, operator string, value func(string) string) string {
	if len(sources) == 1 {
		return destination + " := " + destination + " " + operator + " " + value(sources[0])
	}
	right := value(sources[1])
	if len(sources) == 3 {
		right = "(" + armShift(right, sources[2]) + ")"
	}
	return destination + " := " + value(sources[0]) + " " + operator + " " + right
}

// Go puts the update displacement before the base register in both modes.
func writeback(args []string, pre bool) string {
	if len(args) != 2 {
		return ""
	}
	for i, arg := range args {
		m := plan9Address.FindStringSubmatch(arg)
		if len(m) == 0 || m[1] == "" || m[2] == "" || m[3] != "" {
			continue
		}
		addr := []string{"[" + m[2] + "]", m[1]}
		if pre {
			addr = []string{"[" + m[2] + ", " + m[1] + "]!"}
		}
		regs := args[1-i]
		return explainNativeAccess(strings.Trim(regs, "()"), i == 1, strings.Contains(regs, ","), addr)
	}
	return ""
}
